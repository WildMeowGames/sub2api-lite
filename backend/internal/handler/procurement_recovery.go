package handler

import (
	"context"
	"encoding/json"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/google/uuid"
	cache "github.com/patrickmn/go-cache"
)

// Only the public catalogue projection is recoverable. There is no purchase
// command, buyer profile, cookie, order response or WZYP token in this record.
type savedLookup struct {
	Result    merchantSnapshot `json:"result"`
	Checkout  bool             `json:"checkout"`
	Want      merchantChoice   `json:"want"`
	Completed time.Time        `json:"completed"`
	Shop16688 string           `json:"shop_16688,omitempty"`
	Channels  map[string]int64 `json:"channels,omitempty"`
	Estimates []savedEstimate  `json:"estimates,omitempty"`
}

type savedEstimate struct {
	Choice   merchantChoice   `json:"choice"`
	Progress merchantProgress `json:"progress"`
	Amount   *merchantTotal   `json:"amount,omitempty"`
}

func (j *merchantLookup) ttl() time.Duration {
	ttl := 15 * time.Minute
	extend := func(p merchantProgress) {
		if p.RetryAt != nil {
			ttl = max(ttl, time.Until(*p.RetryAt))
		}
	}
	extend(j.Stock)
	extend(j.Payment)
	for _, q := range j.estimates {
		extend(q.Progress)
	}
	return ttl
}

// Snapshot changes only. Polling has no database cost. Release the shared lock
// before any I/O and use increasing revisions to order concurrent completions.
func (f *procurementFeed) unlockLookup(j *merchantLookup) {
	if !j.dirty || f.checkpoints == nil {
		f.lookupMu.Unlock()
		return
	}
	j.dirty = false
	if current, _ := f.pages.Get(j.key); current != j {
		f.lookupMu.Unlock()
		return
	}
	value := savedLookup{Result: j.merchantSnapshot, Checkout: j.checkout, Want: j.want,
		Completed: j.completed, Channels: j.channels}
	if goods16688.MatchString(j.link) && j.hasStore() {
		value.Shop16688 = j.shopNo
	}
	for choice, q := range j.estimates {
		value.Estimates = append(value.Estimates, savedEstimate{choice, q.Progress, q.merchantTotal})
	}
	f.revision = max(f.revision+1, time.Now().UnixNano())
	row := service.LiteMarketRead{Link: j.link, Revision: f.revision, ExpiresAt: time.Now().Add(j.ttl())}
	f.lookupMu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	var err error
	row.Snapshot, err = json.Marshal(value)
	if err != nil || f.checkpoints.SaveMarketRead(ctx, row) != nil {
		service.RecordLiteActivity(f.journal, service.LiteActivity{Trace: value.Result.Trace, Scope: "market", Step: "save_lookup", Outcome: "failed", Reason: "storage"})
	}
}

func (f *procurementFeed) restoreLookups() {
	if f.checkpoints == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	rows, err := f.checkpoints.MarketReads(ctx)
	if err != nil {
		service.RecordLiteActivity(f.journal, service.LiteActivity{Scope: "market", Step: "restore_lookup", Outcome: "failed", Reason: "storage"})
		return
	}
	f.lookupMu.Lock()
	defer f.lookupMu.Unlock()
	for _, row := range rows {
		f.revision = max(f.revision, row.Revision)
		var saved savedLookup
		if !row.ExpiresAt.After(time.Now()) || (!goods16688.MatchString(row.Link) && !goodsWZYP.MatchString(row.Link)) ||
			json.Unmarshal(row.Snapshot, &saved) != nil || uuid.Validate(saved.Result.Trace) != nil {
			continue
		}
		j := &merchantLookup{merchantSnapshot: saved.Result, link: row.Link, key: "item:" + row.Link,
			completed: saved.Completed, checkout: saved.Checkout, want: saved.Want, estimates: make(map[merchantChoice]*estimateJob)}
		j.shopNo, j.channels = saved.Shop16688, saved.Channels
		// A terminal failure can have been persisted just before finishLookup.
		// It must not trigger another request, in particular for a challenge.
		if j.Stock.State == "failed" || j.Payment.State == "failed" {
			if j.Pending {
				j.completed = time.Now()
			}
			j.Pending = false
			if j.Stock.State == "failed" && j.checkout {
				j.Payment = merchantProgress{State: "blocked", Reason: "details_required"}
			}
		}
		f.pages.Set(j.key, j, time.Until(row.ExpiresAt))
		if j.Pending {
			onlyPayment := j.Stock.State == "ready" || j.Stock.State == "hidden"
			if onlyPayment && !j.hasStore() {
				// WZYP's public shop identifier is reacquired from the product.
				j.Stock = merchantProgress{State: "queued", RetryAt: j.Payment.RetryAt}
				j.PriceCheck = j.Stock
				onlyPayment = false
			}
			f.pages.Set(j.key, j, cache.NoExpiration)
			f.lookups++
			go f.resumeLookup(j, onlyPayment, nil)
			continue
		}
		if j.Payment.State != "ready" {
			continue
		}
		for _, v := range saved.Estimates {
			c := v.Choice
			if !c.valid() || j.channels[c.Method] <= 0 || c.Quantity < j.Minimum || (j.Maximum != nil && c.Quantity > *j.Maximum) {
				continue
			}
			q := &estimateJob{estimateStatus{merchantChoice: c, Progress: v.Progress, merchantTotal: v.Amount}}
			j.estimates[c] = q
			if q.Progress.State == "ready" || q.Progress.State == "failed" {
				continue
			}
			f.lookups++
			go f.resumeLookup(j, false, q)
		}
	}
}

func (f *procurementFeed) resumeLookup(j *merchantLookup, payment bool, q *estimateJob) {
	event := service.LiteActivity{Scope: "market", Step: "restore_lookup", Trace: j.Trace, Outcome: "retry", Reason: "interrupted"}
	if q != nil {
		event.Info.Method, event.Info.Quantity = q.Method, int64(q.Quantity)
	}
	service.RecordLiteActivity(f.journal, event)
	if q != nil {
		f.runEstimate(j, q)
	} else {
		f.runLookup(j, payment)
	}
}
