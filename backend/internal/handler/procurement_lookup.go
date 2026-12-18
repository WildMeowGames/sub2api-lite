package handler

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	cache "github.com/patrickmn/go-cache"
)

type merchantProgress struct {
	State   string     `json:"state"`
	Attempt int        `json:"attempt,omitempty"`
	Reason  string     `json:"reason,omitempty"`
	RetryAt *time.Time `json:"retry_at,omitempty"`
}

type merchantSnapshot struct {
	Estimate *estimateStatus `json:"estimate,omitempty"`
	purchaseLimits
	Trace      string           `json:"trace_id"`
	Stock      merchantProgress `json:"stock"`
	PriceCheck merchantProgress `json:"price"`
	Payment    merchantProgress `json:"payment"`
	CheckedAt  *time.Time       `json:"checked_at,omitempty"`
	Pending    bool             `json:"pending"`
}

// One job per public product, shared by hover, checkout and multiple tabs.
// Progress requests reuse the current job. The browser never owns the worker.
// Preserve old values for display while refreshing. Only "ready" is current.
type merchantLookup struct {
	merchantSnapshot
	link, key string
	checkout  bool
	completed time.Time
	want      merchantChoice
	estimates map[merchantChoice]*estimateJob
	dirty     bool
}

func (h *WorkspaceHandler) ProcurementLimits(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	link := c.Query("url")
	if !goods16688.MatchString(link) && !goodsWZYP.MatchString(link) {
		response.BadRequest(c, "Unsupported item link")
		return
	}
	if h.offers == nil {
		response.Error(c, http.StatusServiceUnavailable, "报价服务不可用")
		return
	}
	choice := merchantChoice{Method: c.Query("method")}
	choice.Quantity, _ = strconv.Atoi(c.Query("quantity"))
	if c.Query("quantity") != "" && !choice.valid() {
		response.BadRequest(c, "请核对数量和支付方式")
		return
	}
	snapshot, ok := h.offers.lookupSnapshot(link, c.Query("checkout") == "1", c.Query("poll") == "1", c.Query("retry") == "1", choice)
	if !ok {
		response.Error(c, http.StatusServiceUnavailable, "查询排队中，请稍后重试")
		return
	}
	response.Success(c, snapshot)
}

func (f *procurementFeed) lookupSnapshot(link string, checkout, poll, retry bool, choices ...merchantChoice) (merchantSnapshot, bool) {
	var choice merchantChoice
	if checkout && len(choices) > 0 {
		choice = choices[0]
	}
	key := "item:" + link
	f.lookupMu.Lock()
	v, found := f.pages.Get(key)
	j, _ := v.(*merchantLookup)
	defer func() { f.unlockLookup(j) }()
	if !found {
		j = &merchantLookup{link: link, key: key}
	}
	payment := checkout
	if j.Pending {
		if payment && !poll && choice.valid() && j.want != choice {
			j.want = choice
			j.dirty = true
		}
		if payment && !poll && !j.checkout {
			j.checkout = true
			j.Payment = merchantProgress{State: "waiting"}
			j.dirty = true
		}
		return j.merchantSnapshot, true
	}
	if found && retry && choice.valid() && j.Payment.State == "ready" {
		if quote := j.estimates[choice]; quote != nil && quote.Progress.State == "failed" {
			return f.withEstimate(j, choice, true), true
		}
	}
	if found && poll {
		return f.withEstimate(j, choice, false), true
	}
	now := time.Now()
	// Retrying with a new trace must not defeat a merchant's Retry-After.
	if quote := j.estimates[choice]; quote != nil && quote.Progress.RetryAt != nil && now.Before(*quote.Progress.RetryAt) {
		return f.withEstimate(j, choice, false), true
	}
	if j.Stock.RetryAt != nil && now.Before(*j.Stock.RetryAt) || j.Payment.RetryAt != nil && now.Before(*j.Payment.RetryAt) {
		return j.merchantSnapshot, true
	}
	// A failed payment lookup may be retried without refetching valid details.
	onlyPayment := payment && j.CheckedAt != nil && now.Sub(*j.CheckedAt) < 30*time.Second &&
		(j.Payment.State == "idle" || retry && j.Payment.State == "failed") && j.hasStore() &&
		j.Stock.State != "failed"
	if !onlyPayment && !retry && now.Sub(j.completed) < 30*time.Second && !(payment && j.Payment.State == "idle") {
		return f.withEstimate(j, choice, false), true
	}
	if f.lookups >= 36 {
		return merchantSnapshot{}, false
	}
	if !onlyPayment {
		// A late quote belongs to the old trace, including its checkpoint.
		j = &merchantLookup{link: link, key: key, merchantSnapshot: j.merchantSnapshot}
		j.Trace = uuid.NewString()
		j.Stock = merchantProgress{State: "queued"}
		j.PriceCheck = j.Stock
		j.Methods = nil
		j.Payment = merchantProgress{State: "idle"}
	}
	j.checkout = payment
	j.want = choice
	if payment {
		j.Payment = merchantProgress{State: "waiting"}
	}
	j.Pending, j.dirty = true, true
	f.lookups++
	f.pages.Set(key, j, cache.NoExpiration)
	go f.runLookup(j, onlyPayment)
	return j.merchantSnapshot, true
}

func (f *procurementFeed) finishLookup(j *merchantLookup) {
	j.Pending = false
	j.dirty = true
	j.completed = time.Now()
	f.lookups--
	f.pages.Set(j.key, j, j.ttl())
}

func (f *procurementFeed) runLookup(j *merchantLookup, onlyPayment bool) {
	if !onlyPayment {
		result, ok := f.merchantRead(j, false, nil)
		f.lookupMu.Lock()
		if !ok {
			if j.checkout {
				j.Payment = merchantProgress{State: "blocked", Reason: "details_required"}
			}
			f.finishLookup(j)
			f.unlockLookup(j)
			return
		}
		now := time.Now().UTC()
		j.CheckedAt = &now
		j.dirty = true
		j.purchaseLimits = result
		j.Stock.State = "ready"
		if j.Maximum == nil {
			j.Stock.State = "hidden"
		}
		j.PriceCheck.State = "ready"
		if j.Price == nil {
			j.PriceCheck.State = "hidden"
		}
		if !j.hasStore() {
			j.Payment = merchantProgress{State: "manual"}
		}
		if !j.checkout || j.Payment.State == "manual" {
			f.finishLookup(j)
			f.unlockLookup(j)
			return
		}
		f.unlockLookup(j)
	}
	result, ok := f.merchantRead(j, true, nil)
	f.lookupMu.Lock()
	if ok {
		j.Methods, j.channels = result.Methods, result.channels
		j.Payment.State = "ready"
		if len(j.Methods) == 0 {
			j.Payment.State = "manual"
		}
	}
	f.finishLookup(j)
	f.withEstimate(j, j.want, false)
	f.unlockLookup(j)
}

func (j *merchantLookup) hasStore() bool {
	if goods16688.MatchString(j.link) {
		return shop16688.MatchString(j.shopNo)
	}
	return j.shopNo != "" && len(j.shopNo) <= 256
}

// Retry only catalog reads. Order creation, payment and delivery are never
// submitted by this worker, including after a lost response.
func (f *procurementFeed) merchantRead(j *merchantLookup, payment bool, quote *estimateJob) (purchaseLimits, bool) {
	step, platform, item := "product_detail", "wzyp", ""
	if match := goods16688.FindStringSubmatch(j.link); match != nil {
		platform, item = "16688", match[1]
	} else {
		item = goodsWZYP.FindStringSubmatch(j.link)[1]
	}
	if payment {
		step = "payment_methods"
	}
	if quote != nil {
		step = "quote_total"
	}
	record := service.LiteActivity{Trace: j.Trace, Scope: "market", Step: step, Outcome: "started", Info: service.LiteActivityInfo{Source: platform, Item: item}}
	if quote != nil {
		record.Info.Method = quote.Method
		record.Info.Quantity = int64(quote.Quantity)
	}
	f.lookupMu.Lock()
	previous := j.Stock
	if quote != nil {
		previous = quote.Progress
	} else if payment {
		previous = j.Payment
	}
	f.lookupMu.Unlock()
	if previous.RetryAt != nil && previous.RetryAt.After(time.Now()) {
		time.Sleep(time.Until(*previous.RetryAt))
	}
	service.RecordLiteActivity(f.journal, record)
	report := func(progress merchantProgress) {
		f.lookupMu.Lock()
		if quote != nil {
			quote.Progress = progress
		} else if payment {
			j.Payment = progress
		} else {
			j.Stock = progress
			j.PriceCheck = progress
		}
		j.dirty = true
		f.unlockLookup(j)
	}
	if previous.Attempt > len(f.retryDelay) {
		report(merchantProgress{State: "failed", Attempt: previous.Attempt, Reason: "interrupted"})
		record.Outcome, record.Reason, record.Info.Attempt = "failed", "interrupted", previous.Attempt
		service.RecordLiteActivity(f.journal, record)
		return purchaseLimits{}, false
	}
	for attempt := previous.Attempt + 1; ; attempt++ {
		f.slots <- struct{}{}
		report(merchantProgress{State: "checking", Attempt: attempt})
		start := time.Now()
		var result purchaseLimits
		var err error
		if quote != nil {
			result.estimate, err = f.quoteTotal(context.Background(), j, item, quote.merchantChoice)
		} else if payment {
			result, err = f.paymentMethods(context.Background(), j.link, j.shopNo, item)
		} else {
			result, err = f.lookupLimits(context.Background(), j.link)
		}
		<-f.slots
		record.Info = service.LiteActivityInfo{Source: platform, Item: item, Attempt: attempt, DurationMS: time.Since(start).Milliseconds()}
		if quote != nil {
			record.Info.Method = quote.Method
			record.Info.Quantity = int64(quote.Quantity)
			if result.estimate != nil {
				record.Info.Total = &result.estimate.Total
				record.Info.Fee = result.estimate.Fee
			}
		}
		if err == nil {
			record.Outcome, record.Reason, record.Info.Status = "ok", "", 200
			record.Info.Minimum, record.Info.Maximum, record.Info.Price, record.Info.Methods = result.Minimum, result.Maximum, result.Price, result.Methods
			service.RecordLiteActivity(f.journal, record)
			return result, true
		}
		var problem *merchantError
		if !errors.As(err, &problem) {
			problem = &merchantError{reason: "invalid_response"}
		}
		record.Reason, record.Info.Status = problem.reason, problem.status
		progress := merchantProgress{Attempt: attempt, Reason: problem.reason, State: "failed"}
		wait := problem.wait
		if problem.transient && attempt <= len(f.retryDelay) && wait <= time.Minute {
			wait = max(wait, f.retryDelay[attempt-1])
			progress.State = "retrying"
		}
		if wait > 0 {
			t := time.Now().Add(wait).UTC()
			progress.RetryAt = &t
			record.Info.RetryMS = wait.Milliseconds()
		}
		report(progress)
		if progress.State == "failed" {
			record.Outcome = "failed"
			service.RecordLiteActivity(f.journal, record)
			return purchaseLimits{}, false
		}
		record.Outcome = "retry"
		service.RecordLiteActivity(f.journal, record)
		time.Sleep(wait)
	}
}
