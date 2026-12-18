package handler

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"

	cache "github.com/patrickmn/go-cache"
	"github.com/shopspring/decimal"
)

type merchantChoice struct {
	Method   string `json:"method"`
	Quantity int    `json:"quantity"`
}

func (c merchantChoice) valid() bool {
	return c.Quantity >= 1 && c.Quantity <= 10000 && (c.Method == "wechat" || c.Method == "alipay")
}
func (c merchantChoice) key(trace string) string {
	return fmt.Sprintf("total:%s:%s:%d", trace, c.Method, c.Quantity)
}

// Quoted fees may have four decimals. The total is already rounded by the
// merchant and must not be reconstructed by multiplying a one-unit quote.
type merchantTotal struct {
	Total    int64  `json:"total"`
	Fee      string `json:"fee,omitempty"`
	BuyerFee *bool  `json:"buyer_fee,omitempty"`
	Subtotal *int64 `json:"subtotal,omitempty"`
}
type estimateStatus struct {
	merchantChoice
	Progress merchantProgress `json:"progress"`
	*merchantTotal
}
type estimateJob struct{ estimateStatus }

var quoteAmount = regexp.MustCompile(`^[0-9]{1,10}(\.[0-9]{1,6})?$`)

func quoteDecimal(raw json.RawMessage) (decimal.Decimal, bool) {
	v := strings.Trim(string(raw), "\"")
	if !quoteAmount.MatchString(v) {
		return decimal.Zero, false
	}
	d, err := decimal.NewFromString(v)
	return d, err == nil
}
func quoteMinor(raw json.RawMessage) (int64, bool) {
	d, ok := quoteDecimal(raw)
	minor := d.Shift(2)
	return minor.IntPart(), ok && minor.IsInteger()
}

func (f *procurementFeed) quoteTotal(ctx context.Context, j *merchantLookup, item string, c merchantChoice) (*merchantTotal, error) {
	params := map[string]any{"channel_id": j.channels[c.Method], "quantity": c.Quantity, "coupon_code": ""}
	var url string
	if goods16688.MatchString(j.link) {
		url = "https://www.16688.com.cn/shopApi/payment/quotePrice"
		params["shop_no"], params["goods_no"] = j.shopNo, item
	} else {
		url = "https://wzyp.cn/shopApi/Shop/getGoodsPrice"
		params["goods_key"] = item
	}
	var reply struct {
		Code int `json:"code"`
		Data struct {
			Quantity *int            `json:"quantity"`
			Total    json.RawMessage `json:"total_amount"`
			Subtotal json.RawMessage `json:"goods_total_amount"`
			Fee      json.RawMessage `json:"fee"`
			Payer    *int            `json:"fee_payer"`
		} `json:"data"`
	}
	if err := f.publicItemRequest(ctx, url, params, &reply); err != nil {
		return nil, err
	}
	total, ok := quoteMinor(reply.Data.Total)
	if reply.Code != 1 || !ok || total <= 0 || reply.Data.Quantity != nil && *reply.Data.Quantity != c.Quantity {
		return nil, &merchantError{status: 200, reason: "quote_unconfirmed"}
	}
	result := &merchantTotal{Total: total}
	if value, ok := quoteMinor(reply.Data.Subtotal); ok {
		result.Subtotal = &value
	}
	if fee, ok := quoteDecimal(reply.Data.Fee); ok {
		result.Fee = fee.String()
	}
	if payer := reply.Data.Payer; payer != nil && (*payer == 0 || *payer == 1) {
		buyer := *payer == 1
		result.BuyerFee = &buyer
	}
	return result, nil
}

// Called under lookupMu. Each distinct quantity and payment channel has an
// independent result. A late answer cannot replace a newer selection.
func (f *procurementFeed) withEstimate(j *merchantLookup, c merchantChoice, retry bool) merchantSnapshot {
	s := j.merchantSnapshot
	if !c.valid() || s.Payment.State != "ready" || s.channels[c.Method] <= 0 ||
		c.Quantity < s.Minimum || s.Maximum != nil && c.Quantity > *s.Maximum {
		return s
	}
	key := c.key(s.Trace)
	v, ok := f.pages.Get(key)
	job, _ := v.(*estimateJob)
	if ok && retry && job.Progress.State == "failed" && (job.Progress.RetryAt == nil || !job.Progress.RetryAt.After(time.Now())) {
		ok = false
	}
	if !ok {
		if f.lookups >= 36 {
			s.Estimate = &estimateStatus{merchantChoice: c, Progress: merchantProgress{State: "failed", Reason: "busy"}}
			return s
		}
		job = &estimateJob{estimateStatus{merchantChoice: c, Progress: merchantProgress{State: "queued"}}}
		f.lookups++
		f.pages.Set(key, job, cache.NoExpiration)
		// Copy all identifiers before releasing the lock. Refresh may replace the
		// original job's information while this quote is in flight.
		item := *j
		go func() {
			result, ok := f.merchantRead(&item, false, job)
			f.lookupMu.Lock()
			defer f.lookupMu.Unlock()
			if ok {
				job.merchantTotal = result.estimate
				job.Progress.State = "ready"
			}
			f.lookups--
			ttl := 15 * time.Minute
			if job.Progress.RetryAt != nil {
				ttl = max(ttl, time.Until(*job.Progress.RetryAt))
			}
			f.pages.Set(key, job, ttl)
		}()
	}
	status := job.estimateStatus
	s.Estimate = &status
	s.Pending = status.Progress.State != "ready" && status.Progress.State != "failed"
	return s
}

// Use server-observed quote fields only. The client can choose a local plan
// without a quote, but cannot supply its own merchant-confirmed total.
func (f *procurementFeed) attachStoreQuote(p map[string]any, link string, qty int) {
	f.lookupMu.Lock()
	defer f.lookupMu.Unlock()
	trace, _ := p["lookup_trace"].(string)
	delete(p, "lookup_trace")
	v, ok := f.pages.Get("item:" + link)
	if !ok || trace == "" || p["currency"] != "CNY" {
		return
	}
	j := v.(*merchantLookup)
	if j.Trace != trace {
		return
	}
	p["lookup_trace"] = trace
	if j.PriceCheck.State == "ready" {
		p["store_price"] = j.Price
	}
	method, _ := p["method"].(string)
	choice := merchantChoice{Method: method, Quantity: qty}
	if v, ok := f.pages.Get(choice.key(trace)); ok {
		quote := v.(*estimateJob)
		if quote.Progress.State == "ready" {
			p["store_estimate"] = quote.merchantTotal
		}
	}
}
