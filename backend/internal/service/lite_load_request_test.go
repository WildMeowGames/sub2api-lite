//go:build unit

package service

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

type liteRequestCache struct {
	*stubConcurrencyCacheForTest
}

func (liteRequestCache) ReleaseAccountSlot(context.Context, int64, string) error { return nil }
func (liteRequestCache) AcquireLeastBusyAccount(_ context.Context, c []AccountWithConcurrency, _ string) (int64, error) {
	if len(c) == 0 {
		return 0, nil
	}
	return c[len(c)-1].ID, nil
}

type meterTestSink struct {
	calls        int
	beforeCommit func()
	last         []AccountLoadMinute
}

func (w *meterTestSink) SaveAccountLoad(_ context.Context, _ time.Time, records []AccountLoadMinute) error {
	w.calls++
	w.last = records
	if w.beforeCommit != nil {
		w.beforeCommit()
		w.beforeCommit = nil
	}
	return nil
}

func TestLiteLoadRequestReleaseAndWriteRace(t *testing.T) {
	now := time.Date(2026, 12, 18, 12, 0, 2, 0, time.UTC)
	c := liteRequestCache{&stubConcurrencyCacheForTest{acquireResult: true}}
	svc := NewConcurrencyService(c)
	m := newAccountLoadMeter(func() time.Time { return now })
	svc.loadMeter.Store(m)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	first, err := svc.AcquireAccountSlot(ctx, 8, 4)
	if err != nil || !first.Acquired {
		t.Fatal("fixed slot")
	}
	id, release, err := svc.acquireLeastBusy(ctx, c, []AccountWithConcurrency{{ID: 7}, {ID: 8}})
	if id != 8 || err != nil {
		t.Fatal("selected slot")
	}
	now = now.Add(time.Second)
	cancel()
	first.ReleaseFunc()
	first.ReleaseFunc()
	now = now.Add(time.Second)
	release()
	release()
	c.acquireResult = false
	failed, err := svc.AcquireAccountSlot(context.Background(), 8, 1)
	if err != nil || failed.Acquired {
		t.Fatal("queued request acquired slot")
	}
	w := &meterTestSink{beforeCommit: func() {
		next, _ := svc.AcquireAccountSlot(context.Background(), 8, -1)
		now = now.Add(3 * time.Second)
		next.ReleaseFunc()
	}}
	m.flush(w)
	if len(w.last) != 1 || w.last[0].Starts != 2 || w.last[0].Peak != 2 || w.last[0].BusyMS != 3000 {
		t.Fatalf("incorrect first snapshot: %+v", w.last)
	}
	m.flush(w)
	if w.calls != 2 || w.last[0].BusyMS != 6000 || w.last[0].Starts != 3 {
		t.Fatal("dropped concurrent update")
	}
	for range 5 {
		now = now.Add(time.Second * 10)
		m.flush(w)
	}
	if w.calls != 2 {
		t.Fatal("unchanged minute was written more than once")
	}
	now = now.Add(time.Minute)
	m.flush(w)
	if len(m.pending) != 0 || len(m.active) != 0 || w.calls != 2 {
		t.Fatal("closed minute replayed or slot leaked")
	}
}

// In-process HTTP handler with the real slot acquire/release path and a
// deterministic local cache. No vendor or network latency is part of this test.
func BenchmarkLiteLoadMeterRequest(b *testing.B) {
	for _, enabled := range []bool{false, true} {
		name := "off"
		if enabled {
			name = "on"
		}
		b.Run(name, func(b *testing.B) {
			c := liteRequestCache{&stubConcurrencyCacheForTest{acquireResult: true}}
			svc := NewConcurrencyService(c)
			if enabled {
				svc.loadMeter.Store(newAccountLoadMeter(time.Now))
			}
			handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				slot, err := svc.AcquireAccountSlot(r.Context(), 7, 5)
				if err != nil || !slot.Acquired {
					b.Fatal("slot unavailable")
				}
				defer slot.ReleaseFunc()
				w.WriteHeader(http.StatusNoContent)
			})
			req := httptest.NewRequest("GET", "http://localhost/synthetic", nil)
			b.ReportAllocs()
			for b.Loop() {
				handler.ServeHTTP(httptest.NewRecorder(), req)
			}
		})
	}
}
