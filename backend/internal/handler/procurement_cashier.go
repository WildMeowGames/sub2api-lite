package handler

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type checkoutRules struct {
	manual, password, custom bool
	kind, contact            string
}

type cashierRequest struct {
	Request string `json:"request"`
	Link    string `json:"url"`
	Product string `json:"product"`
	Offer   string `json:"offer_id"`
	Source  string `json:"source_id"`
	Offset  int    `json:"offset"`
	Unit    int64  `json:"unit_price"`
	Limit   int64  `json:"max_total"`
	With    int64  `json:"with_order"`
	Members int    `json:"expected_members"`
	Visitor string `json:"visitor"`
	merchantChoice
}

type cashierReply struct {
	Code *int `json:"code"`
	Data struct {
		Trade   string          `json:"trade_no"`
		Total   json.RawMessage `json:"total_amount"`
		PayURL  string          `json:"pay_url"`
		PayLink string          `json:"payurl"`
	} `json:"data"`
}

type cashierSession struct {
	URL     string `json:"url"`
	Visitor string `json:"visitor,omitempty"`
}

func (h *WorkspaceHandler) readCashier(value string) (s cashierSession) {
	plain, err := h.cipher.Decrypt(value)
	if err != nil || json.Unmarshal([]byte(plain), &s) != nil {
		return cashierSession{}
	}
	return s
}

var cashierTrade = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)
var cashierMobile = regexp.MustCompile(`^1[0-9]{10}$`)
var cashierQQ = regexp.MustCompile(`^[0-9]{5,12}$`)
var cashierWechat = regexp.MustCompile(`^[a-zA-Z][-_a-zA-Z0-9]{5,19}$`)
var cashierHost = regexp.MustCompile(`^[a-zA-Z0-9.-]+\.[a-zA-Z]{2,63}$`)

// Cashier links come from the store, never from the client. Only the user's
// browser navigates to one. The server never fetches the returned URL.
func allowedCashier(link string) bool {
	u, err := url.Parse(link)
	if err != nil || strings.ContainsAny(link, "\\\r\n\t ") || len(link) > 8192 || u.Scheme != "https" || u.User != nil || (u.Port() != "" && u.Port() != "443") {
		return false
	}
	host := strings.ToLower(u.Hostname())
	return cashierHost.MatchString(host) && net.ParseIP(host) == nil && !strings.HasSuffix(host, ".localhost") && !strings.HasSuffix(host, ".local")
}

func contactAllowed(format, value string) bool {
	switch format {
	case "email":
		return purchaseEmail.MatchString(value)
	case "mobile":
		return cashierMobile.MatchString(value)
	case "qq":
		return cashierQQ.MatchString(value)
	case "wechat":
		return cashierWechat.MatchString(value)
	case "", "any":
		n := len(utf16.Encode([]rune(value)))
		return n >= 6 && n <= 64
	}
	return false
}

func (i cashierRequest) form(item string, l purchaseLimits, p purchaseProfile) (endpoint string, body map[string]any, issue string) {
	channel := l.channels[i.Method]
	if channel <= 0 {
		return "", nil, "请选择该商家支持的支付方式"
	}
	body = map[string]any{"quantity": i.Quantity, "channel_id": channel}
	if goods16688.MatchString(i.Link) {
		if l.rules.manual {
			return "", nil, "此商品为人工发货，请在商家页确认发货时间"
		}
		if !purchaseEmail.MatchString(p.Email) {
			return "", nil, "请在购买资料里填写联系邮箱"
		}
		if v, err := uuid.Parse(i.Visitor); err != nil || v == uuid.Nil || v.String() != i.Visitor {
			return "", nil, "请刷新页面后重试"
		}
		body["goods_no"], body["shop_no"], body["contact_email"] = item, l.shopNo, p.Email
		body["extend"] = map[string]string{"visitor_key": i.Visitor}
		return "https://www.16688.com.cn/shopApi/order/create", body, ""
	}
	if l.rules.kind != "card" || l.rules.custom {
		return "", nil, "此商品需要选项或补充信息，请在商家页确认"
	}
	contact := p.Contact
	if l.rules.contact == "email" && p.Email != "" {
		contact = p.Email
	}
	if !contactAllowed(l.rules.contact, contact) {
		label := map[string]string{"mobile": "11 位手机号", "email": "邮箱", "qq": "QQ 号", "wechat": "微信号"}[l.rules.contact]
		if label == "" {
			label = "6 至 64 位联系方式"
		}
		return "", nil, "请在购买资料里填写" + label
	}
	body["goods_key"], body["contact"], body["coupon_code"] = item, contact, ""
	body["extend"], body["select_cards_ids"] = struct{}{}, []int{}
	if l.rules.password {
		if p.Password == "" || weakOrderPassword(p.Password) {
			return "", nil, "请在购买资料里设置独立的查单密码"
		}
		body["query_password"] = p.Password
	}
	return "https://wzyp.cn/shopApi/Pay/order", body, ""
}

func (h *WorkspaceHandler) ResumeCashier(c *gin.Context) {
	middleware.SkipAudit(c)
	c.Header("Cache-Control", "no-store")
	repo, ok := h.repo.(service.LiteCashier)
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if !ok || h.cipher == nil || err != nil || id < 1 {
		response.BadRequest(c, "请核对原采购单")
		return
	}
	sealed, err := repo.CashierURL(c.Request.Context(), id)
	if err == nil {
		link := h.readCashier(sealed).URL
		if allowedCashier(link) {
			response.Success(c, gin.H{"id": id, "url": link})
			return
		}
	}
	response.BadRequest(c, "原付款链接不可用，请核对商家订单")
}

func (h *WorkspaceHandler) OpenCashier(c *gin.Context) {
	middleware.SkipAudit(c)
	c.Header("Cache-Control", "no-store")
	repo, ok := h.repo.(service.LiteCashier)
	var in cashierRequest
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 16<<10)
	if !ok || h.offers == nil || h.settings == nil || h.cipher == nil {
		response.InternalError(c, "本地收银台暂不可用")
		return
	}
	if c.GetHeader("X-Lite-Console") != "1" || c.ContentType() != "application/json" || c.ShouldBindJSON(&in) != nil || in.Link == "" ||
		!in.valid() || in.Unit <= 0 || in.Unit > 999999999999 || in.Limit <= 0 || in.Limit > 999999999999 ||
		(in.Product != "account" && in.Product != "phone") || in.Offset < 0 || in.Offset > procurementMaxOffset || in.Offset%procurementPageSize != 0 {
		response.BadRequest(c, "请核对商品、数量和支付方式")
		return
	}
	req, err := uuid.Parse(in.Request)
	if err != nil || req == uuid.Nil {
		response.BadRequest(c, "请刷新页面后重试")
		return
	}
	trace := req.String()
	c.Header("X-Lite-Trace", trace)
	started := time.Now()
	event := service.LiteActivity{Trace: trace, Scope: "purchase", Step: "cashier_check", Outcome: "failed", Reason: "invalid_input",
		Info: service.LiteActivityInfo{Quantity: int64(in.Quantity), Method: in.Method}}
	defer func() {
		event.Info.DurationMS = time.Since(started).Milliseconds()
		service.RecordLiteActivity(h.repo, event)
	}()
	// Build a new, bounded local record. No profile, visitor, payment URL or
	// arbitrary client fields can flow through to the ledger or activity log.
	draft := map[string]any{"product": in.Product, "source_id": in.Source, "offer_id": in.Offer, "url": in.Link,
		"quantity": float64(in.Quantity), "method": in.Method, "currency": "CNY", "unit_price": float64(in.Unit), "offset": float64(in.Offset)}
	if in.With > 0 {
		draft["with_order"], draft["expected_members"] = in.With, in.Members
	}
	if err = h.OrderQuote(c, draft); err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	event.Info.Source = draft["platform"].(string)
	if event.Info.Source == "16688" {
		event.Info.Item = goods16688.FindStringSubmatch(in.Link)[1]
	} else {
		event.Info.Item = goodsWZYP.FindStringSubmatch(in.Link)[1]
	}
	ctx, release := context.WithTimeout(c.Request.Context(), 70*time.Second)
	defer release()
	item := event.Info.Item
	failRead := func(err error) {
		event.Reason = "merchant_rejected"
		var merchant *merchantError
		if errors.As(err, &merchant) {
			event.Reason = merchant.reason
			event.Info.Status = merchant.status
		}
		msg := "暂时无法核对商品，未下单。可从「查看商品」进入商家页。"
		if event.Reason == "verification_required" {
			// The merchant requires a browser before checkout. Preserve this
			// hand-off in the same deduplication scope as direct payment.
			draft["browser_checkout"] = true
			raw, _ := json.Marshal(draft)
			id, acquired, saveErr := repo.StartCashier(ctx, trace, raw)
			if saveErr != nil {
				event.Reason = "storage"
				response.InternalError(c, "未能登记商家页面，请核对我的采购")
				return
			}
			event.OrderID, event.Outcome = id, "attention"
			if !acquired {
				event.Outcome, event.Reason = "replay", "cashier_open"
				response.Success(c, gin.H{"state": "existing", "id": id})
				return
			}
			response.Success(c, gin.H{"state": "browser", "id": id})
			return
		}
		response.BadRequest(c, msg)
	}
	limits, err := h.offers.lookupLimits(ctx, in.Link)
	if err != nil {
		failRead(err)
		return
	}
	lookup := &merchantLookup{link: in.Link, merchantSnapshot: merchantSnapshot{purchaseLimits: limits}}
	if !lookup.hasStore() {
		failRead(nil)
		return
	}
	if in.Quantity < limits.Minimum || limits.Maximum != nil && in.Quantity > *limits.Maximum {
		event.Reason = "quantity_changed"
		response.Success(c, gin.H{"state": "quantity", "minimum": limits.Minimum, "maximum": limits.Maximum})
		return
	}
	event.Step = "payment_methods"
	payment, err := h.offers.paymentMethods(ctx, in.Link, limits.shopNo, item)
	if err != nil {
		failRead(err)
		return
	}
	if payment.channels[in.Method] <= 0 {
		event.Reason = "payment_unavailable"
		response.Success(c, gin.H{"state": "method", "methods": payment.Methods})
		return
	}
	limits.channels = payment.channels
	lookup.channels = payment.channels
	event.Step = "quote_total"
	total, err := h.offers.quoteTotal(ctx, lookup, item, in.merchantChoice)
	if err != nil {
		failRead(err)
		return
	}
	event.Info.Total, event.Info.Fee = &total.Total, total.Fee
	if total.Total > in.Limit {
		event.Outcome, event.Reason = "attention", "price_changed"
		response.Success(c, gin.H{"state": "price", "total": total.Total})
		return
	}
	profile, err := h.purchaseProfile(ctx)
	if err != nil {
		event.Reason = "profile_unavailable"
		response.BadRequest(c, "无法读取购买资料，请重新保存")
		return
	}
	endpoint, body, issue := in.form(item, limits, profile)
	if issue != "" {
		event.Outcome, event.Reason = "attention", "checkout_input"
		response.Success(c, gin.H{"state": "input", "message": issue, "profile": strings.Contains(issue, "购买资料")})
		return
	}
	draft["store_estimate"], draft["store_price"], draft["lookup_trace"] = total, limits.Price, trace
	raw, err := json.Marshal(draft)
	if err != nil {
		response.BadRequest(c, "无法核对报价")
		return
	}
	event.Step, event.Reason = "cashier_order", "storage"
	id, acquired, err := repo.StartCashier(ctx, trace, raw)
	if err != nil {
		response.InternalError(c, "无法保存采购记录，未向商家提交，请查看我的采购")
		return
	}
	event.OrderID = id
	if !acquired {
		event.Outcome, event.Reason = "replay", "cashier_open"
		response.Success(c, gin.H{"state": "existing", "id": id})
		return
	}
	// The reservation is durable now. Never repeat an order request. Finish
	// saving its result even if the browser closes or loses the connection.
	service.RecordLiteActivity(h.repo, service.LiteActivity{Trace: trace, Scope: "purchase", Step: event.Step, Outcome: "started", OrderID: id, Info: event.Info})
	submit, cancel := context.WithTimeout(context.WithoutCancel(ctx), 45*time.Second)
	defer cancel()
	var reply cashierReply
	err = h.offers.merchantRequest(submit, endpoint, body, &reply, in.Visitor)
	event.Outcome, event.Reason = "attention", "cashier_unknown"
	uncertain := func() { response.Success(c, gin.H{"state": "unknown", "id": id}) }
	if err != nil {
		var problem *merchantError
		if errors.As(err, &problem) {
			event.Reason = problem.reason
			event.Info.Status = problem.status
		}
		uncertain()
		return
	}
	event.Info.Status = http.StatusOK
	if reply.Code != nil {
		event.Info.ErrorCode = strconv.Itoa(*reply.Code)
	}
	persist, stop := context.WithTimeout(context.Background(), 10*time.Second)
	defer stop()
	if reply.Code != nil && *reply.Code == 0 && reply.Data.Trade == "" && reply.Data.PayLink == "" && reply.Data.PayURL == "" {
		if repo.FinishCashier(persist, trace, "", "", true) != nil {
			event.Reason = "storage"
			uncertain()
			return
		}
		event.Outcome, event.Reason = "failed", "merchant_rejected"
		response.Success(c, gin.H{"state": "rejected", "id": id})
		return
	}
	trade := reply.Data.Trade
	if reply.Code == nil || *reply.Code != 1 || !cashierTrade.MatchString(trade) {
		uncertain()
		return
	}
	link := reply.Data.PayURL
	if event.Info.Source == "wzyp" {
		link = reply.Data.PayLink
	}
	var sealed string
	priceChanged := false
	if len(reply.Data.Total) != 0 {
		amount, ok := quoteMinor(reply.Data.Total)
		if ok {
			event.Info.Total = &amount
		}
		priceChanged = !ok || amount <= 0 || amount > in.Limit
	}
	if allowedCashier(link) && !priceChanged {
		session := cashierSession{URL: link}
		if event.Info.Source == "16688" {
			session.Visitor = in.Visitor
		}
		raw, _ := json.Marshal(session)
		sealed, err = h.cipher.Encrypt(string(raw))
	}
	if err != nil || sealed == "" {
		sealed = ""
		event.Reason = "cashier_link"
	}
	if priceChanged {
		event.Reason = "price_changed"
	}
	if repo.FinishCashier(persist, trace, trade, sealed, false) != nil {
		event.Reason = "storage"
		uncertain()
		return
	}
	go h.watchCashiers(id)
	if sealed == "" {
		uncertain()
		return
	}
	event.Outcome, event.Reason = "ok", ""
	response.Success(c, gin.H{"state": "ready", "id": id, "url": link, "total": total.Total})
}
