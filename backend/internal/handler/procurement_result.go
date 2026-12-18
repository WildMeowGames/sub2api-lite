package handler

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

// These reads only follow a trade returned by this instance's checkout. No
// lookup by contact, browser cookies, historical trade IDs, or new orders.
func (h *WorkspaceHandler) watchCashiers(id int64) {
	repo, ok := h.repo.(service.CashierResults)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	orders, err := repo.WaitingCashiers(ctx, id)
	cancel()
	if err != nil {
		service.RecordLiteActivity(h.repo, service.LiteActivity{Scope: "purchase", Step: "cashier_status", OrderID: id, Outcome: "failed", Reason: "storage"})
		return
	}
	for _, order := range orders {
		go func(o service.CashierOrder) {
			for n := 0; ; n++ {
				wait := 3 * time.Second
				if n >= 10 {
					wait = 10 * time.Second
				}
				if n >= 25 {
					wait = 30 * time.Second
				}
				if time.Until(o.Until) < wait {
					return
				}
				time.Sleep(wait)
				ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
				current, e := repo.WaitingCashiers(ctx, o.ID)
				cancel()
				if e != nil {
					service.RecordLiteActivity(h.repo, service.LiteActivity{Trace: o.Trace, Scope: "purchase", Step: "cashier_status", OrderID: o.ID, Outcome: "failed", Reason: "storage"})
					continue
				}
				if len(current) != 1 || current[0].Trade != o.Trade || current[0].Observed == "manual" {
					return
				}
				result := h.observePayment(repo, current[0])
				if result != "pending" && result != "syncing" {
					return
				}
			}
		}(order)
	}
}

func (h *WorkspaceHandler) CheckCashier(c *gin.Context) {
	middleware.SkipAudit(c)
	c.Header("Cache-Control", "no-store")
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	repo, ok := h.repo.(service.CashierResults)
	if err != nil || id < 1 || !ok || h.offers == nil || h.cipher == nil {
		response.BadRequest(c, "请核对原采购单")
		return
	}
	rows, err := repo.WaitingCashiers(c.Request.Context(), id)
	if err != nil || len(rows) != 1 {
		response.BadRequest(c, "这笔订单已处理或没有商家单号，请刷新")
		return
	}
	response.Success(c, gin.H{"state": h.observePayment(repo, rows[0])})
}

func (h *WorkspaceHandler) observePayment(repo service.CashierResults, o service.CashierOrder) string {
	state, _, _ := h.offers.requests.Do("payment-result:"+strconv.FormatInt(o.ID, 10), func() (any, error) {
		start := time.Now()
		ev := service.LiteActivity{Trace: o.Trace, OrderID: o.ID, Scope: "purchase", Step: "cashier_status", Outcome: "ok",
			Info: service.LiteActivityInfo{Source: o.Platform, Method: o.Method, Quantity: int64(o.Quantity)}}
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		result, receipt, err := h.readPayment(ctx, o, &ev)
		if err != nil {
			ev.Outcome, ev.Reason = "attention", "invalid_response"
			var problem *merchantError
			if errors.As(err, &problem) {
				ev.Reason = problem.reason
				ev.Info.Status = problem.status
				if problem.transient && problem.status != 429 && problem.wait == 0 {
					if result == "received" {
						result = "syncing"
					} else {
						result = "pending"
					}
				}
			}
		} else {
			ev.Reason = "cashier_" + result
		}
		if result != "pending" {
			save, stop := context.WithTimeout(context.Background(), 8*time.Second)
			if repo.ObserveCashier(save, o.ID, result, receipt) != nil {
				ev.Outcome, ev.Reason = "failed", "storage"
				result = "pending"
			}
			stop()
		}
		ev.Info.DurationMS = time.Since(start).Milliseconds()
		service.RecordLiteActivity(h.repo, ev)
		return result, nil
	})
	return state.(string)
}

type orderStatus struct {
	Code *int            `json:"code"`
	Data json.RawMessage `json:"data"`
}

func storeNumber(value json.RawMessage) int64 {
	n, e := strconv.ParseInt(strings.Trim(string(value), "\""), 10, 64)
	if e != nil {
		return -1
	}
	return n
}

func (h *WorkspaceHandler) readPayment(ctx context.Context, o service.CashierOrder, ev *service.LiteActivity) (string, json.RawMessage, error) {
	session := h.readCashier(o.Sealed)
	wz := o.Platform == "wzyp" && goodsWZYP.MatchString(o.Link)
	if (!wz && (o.Platform != "16688" || !goods16688.MatchString(o.Link))) || !cashierTrade.MatchString(o.Trade) {
		return "manual", nil, errors.New("order")
	}
	path, detail := "https://www.16688.com.cn/shopApi/order/status", "https://www.16688.com.cn/shopApi/order/detail"
	if wz {
		path, detail = "https://wzyp.cn/shopApi/Pay/query", "https://wzyp.cn/shopApi/Order/info"
	}
	params := map[string]any{"trade_no": o.Trade}
	var status orderStatus
	if o.Observed == "syncing" && wz {
		success := 1
		status.Code = &success
	} else if err := h.offers.merchantRequest(ctx, path, params, &status, session.Visitor); err != nil {
		return "manual", nil, err
	}
	ev.Info.Status = 200
	if status.Code == nil {
		return "manual", nil, errors.New("status")
	}
	ev.Info.ErrorCode = strconv.Itoa(*status.Code)
	if *status.Code != 1 {
		if wz && *status.Code == 0 {
			return "pending", nil, nil
		}
		return "manual", nil, errors.New("status")
	}
	if !wz {
		var data struct {
			Status json.RawMessage `json:"status"`
			Trade  string          `json:"trade_no"`
		}
		if json.Unmarshal(status.Data, &data) != nil || (data.Trade != "" && data.Trade != o.Trade) {
			return "manual", nil, errors.New("status")
		}
		switch storeNumber(data.Status) {
		case 0:
			return "pending", nil, nil
		case 2, 3, 1, 4, 5:
		default:
			return "manual", nil, errors.New("status")
		}
		params["visitor_key"] = session.Visitor
	} else {
		params["dump"] = 1
		// The ordinary success page uses just this trade. A contact-based
		// order search and its verification challenge are a separate flow.
	}
	ev.Step = "cashier_result"
	var reply orderStatus
	if err := h.offers.merchantRequest(ctx, detail, params, &reply, session.Visitor); err != nil {
		return "received", nil, err
	}
	if reply.Code == nil {
		return "received", nil, errors.New("details")
	}
	ev.Info.ErrorCode = strconv.Itoa(*reply.Code)
	if *reply.Code != 1 {
		return "received", nil, errors.New("details")
	}
	return receiptFromStore(o, reply.Data, ev)
}

// Keep an allowlist of receipt metadata. The browser opens the merchant's
// original result for delivered items. Never persist the full page or body.
func receiptFromStore(o service.CashierOrder, raw json.RawMessage, ev *service.LiteActivity) (string, json.RawMessage, error) {
	var d map[string]json.RawMessage
	if json.Unmarshal(raw, &d) != nil {
		return "received", nil, errors.New("no details")
	}
	for _, field := range []string{"trade_no", "status", "goods_key", "goods_no", "total_amount", "fee", "transaction_id", "quantity", "paid_time", "success_time", "delivery_hidden", "delivered_time", "cards", "response", "refund_amount"} {
		if _, ok := d[field]; ok {
			ev.Info.Returned = append(ev.Info.Returned, field)
		}
	}
	val := func(key string) string { var s string; _ = json.Unmarshal(d[key], &s); return s }
	var goods struct {
		Key string `json:"goods_key"`
		No  string `json:"goods_no"`
	}
	_ = json.Unmarshal(d["goods"], &goods)
	trade := val("trade_no")
	if trade != o.Trade || (goods.Key != "" && !strings.HasSuffix(o.Link, "/"+goods.Key)) ||
		(goods.No != "" && !strings.HasSuffix(o.Link, "/"+goods.No)) || (val("goods_key") != "" && !strings.HasSuffix(o.Link, "/"+val("goods_key"))) ||
		(val("goods_no") != "" && !strings.HasSuffix(o.Link, "/"+val("goods_no"))) {
		return "received", nil, errors.New("mismatch")
	}
	state := "paid"
	switch storeNumber(d["status"]) {
	case 0:
		return "syncing", nil, nil
	case 1:
	case 4, 5:
		if o.Platform != "16688" {
			return "received", nil, errors.New("status")
		}
	case 2:
		if o.Platform != "16688" {
			return "received", nil, errors.New("status")
		}
		state = "closed"
	case 3:
		if o.Platform != "16688" {
			return "received", nil, errors.New("status")
		}
		state = "refunded"
	default:
		return "received", nil, errors.New("status")
	}
	if n, ok := quoteDecimal(d["refund_amount"]); ok && n.IsPositive() && state == "paid" {
		return "received", nil, errors.New("refund")
	}
	if q := storeNumber(d["quantity"]); q > 0 && q != int64(o.Quantity) {
		return "received", nil, errors.New("quantity")
	}
	result := map[string]any{"payment_state": state, "merchant_order": o.Trade}
	if n, ok := quoteMinor(d["total_amount"]); ok && n > 0 && n <= 999999999999 {
		result["page_amount"] = n
		ev.Info.Total = &n
	}
	if n, ok := quoteDecimal(d["fee"]); ok {
		result["payment_fee"] = n.String()
		ev.Info.Fee = n.String()
	}
	if id := val("transaction_id"); cashierTrade.MatchString(id) {
		result["transaction_no"] = id
	}
	if qty := storeNumber(d["quantity"]); qty > 0 && qty <= 10000 {
		result["quantity"] = qty
		var delivery struct {
			Cards []json.RawMessage `json:"cards"`
		}
		if o.Platform == "wzyp" {
			_ = json.Unmarshal(d["response"], &delivery)
		} else if storeNumber(d["delivery_hidden"]) == 0 || string(d["delivery_hidden"]) == "false" {
			_ = json.Unmarshal(raw, &delivery)
		}
		if n := int64(len(delivery.Cards)); n > 0 && n <= qty && state == "paid" {
			result["delivered"] = n
			ev.Info.Delivered = &n
		}
	}
	for _, k := range []string{"success_time", "paid_time"} {
		if n := storeNumber(d[k]); n > 946684800 && n <= time.Now().Unix()+60 {
			result["paid_at"] = time.Unix(n, 0).UTC()
			break
		}
	}
	receipt, err := json.Marshal(result)
	return state, receipt, err
}
