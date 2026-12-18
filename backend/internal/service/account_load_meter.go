package service

import (
	"context"
	"log/slog"
	"maps"
	"sync"
	"time"
)

// AccountLoadMinute counts successful slot acquisitions. Waiting clients and
// diagnostic calls do not consume a business slot. Milliseconds are apportioned
// across minute boundaries even when a single stream spans many minutes.
type AccountLoadMinute struct {
	ID     int64         `json:"account_id"`
	Minute time.Time     `json:"minute"`
	Peak   int           `json:"peak"`
	Starts int           `json:"starts"`
	BusyMS int64         `json:"busy_ms"`
	Levels map[int]int64 `json:"levels_ms"`
	// Compare generation after I/O to keep changes made while the write was in flight.
	generation, saved uint64
}

type loadWriter interface {
	SaveAccountLoad(context.Context, time.Time, []AccountLoadMinute) error
}
type loadKey struct {
	id     int64
	minute time.Time
}
type loadGauge struct {
	n  int
	at time.Time
}
type accountLoadMeter struct {
	mu      sync.Mutex
	started time.Time
	active  map[int64]loadGauge
	pending map[loadKey]*AccountLoadMinute
	now     func() time.Time
}

func newAccountLoadMeter(now func() time.Time) *accountLoadMeter {
	return &accountLoadMeter{started: now().UTC(), active: make(map[int64]loadGauge), pending: make(map[loadKey]*AccountLoadMinute), now: now}
}
func (m *accountLoadMeter) bucket(id int64, t time.Time) *AccountLoadMinute {
	k := loadKey{id, t.Truncate(time.Minute)}
	b := m.pending[k]
	if b == nil {
		b = &AccountLoadMinute{ID: id, Minute: k.minute, Levels: make(map[int]int64)}
		m.pending[k] = b
	}
	b.generation++
	return b
}
func (m *accountLoadMeter) advance(id int64, g loadGauge, t time.Time) {
	if g.n <= 0 {
		return
	}
	// Avoid filling an unbounded gap after a sleeping host wakes up.
	if g.at.Before(t.Add(-time.Hour)) {
		g.at = t.Add(-time.Hour)
	}
	for g.at.Before(t) {
		b := m.bucket(id, g.at)
		until := b.Minute.Add(time.Minute)
		if t.Before(until) {
			until = t
		}
		elapsed := until.UnixMilli() - g.at.UnixMilli()
		b.Peak = max(b.Peak, g.n)
		b.BusyMS += elapsed * int64(g.n)
		b.Levels[g.n] += elapsed
		g.at = until
	}
}
func (m *accountLoadMeter) change(id int64, delta int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	t := m.now().UTC()
	g := m.active[id]
	m.advance(id, g, t)
	g.n += delta
	if g.n <= 0 {
		delete(m.active, id)
		return
	}
	if delta > 0 {
		b := m.bucket(id, t)
		b.Peak = max(b.Peak, g.n)
		b.Starts++
	}
	g.at = t
	m.active[id] = g
}

// Save absolute counters per process, so retries after an ambiguous database
// response cannot double count. Never do database or JSON work under the lock.
func (m *accountLoadMeter) flush(w loadWriter) {
	m.mu.Lock()
	now := m.now().UTC()
	for id, g := range m.active {
		m.advance(id, g, now)
		g.at = now
		m.active[id] = g
	}
	dropped := 0
	records := make([]AccountLoadMinute, 0, len(m.pending))
	for key, b := range m.pending {
		if b.saved == b.generation {
			if key.minute.Before(now.Truncate(time.Minute)) {
				delete(m.pending, key)
			}
			continue
		}
		if key.minute.Before(now.Add(-time.Hour)) {
			dropped++
			delete(m.pending, key)
			continue
		}
		x := *b
		x.Levels = maps.Clone(b.Levels)
		records = append(records, x)
	}
	m.mu.Unlock()
	if dropped > 0 {
		RecordLiteActivity(w, LiteActivity{Scope: "analysis", Step: "load_gap", Outcome: "failed", Reason: "expired", Info: LiteActivityInfo{Count: dropped}})
	}
	if len(records) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := w.SaveAccountLoad(ctx, m.started, records); err != nil {
		slog.Warn("could not persist account concurrency history")
		RecordLiteActivity(w, LiteActivity{Scope: "analysis", Step: "load_write", Outcome: "retry", Reason: "storage", Info: LiteActivityInfo{Count: len(records)}})
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, r := range records {
		key := loadKey{r.ID, r.Minute}
		b := m.pending[key]
		if b == nil || b.generation != r.generation {
			continue
		}
		b.saved = r.generation
		if r.Minute.Before(now.Truncate(time.Minute)) {
			delete(m.pending, key)
		}
	}
}
func (s *ScheduledTestRunnerService) startLoadMeter(ctx context.Context) {
	a := s.accountTestSvc
	if a == nil || a.openaiGatewayService == nil {
		return
	}
	c := a.openaiGatewayService.concurrencyService
	w, ok := a.accountRepo.(loadWriter)
	if !ok || c == nil {
		return
	}
	meter := newAccountLoadMeter(time.Now)
	c.loadMeter.Store(meter)
	s.loadDone = make(chan struct{})
	go func() {
		defer close(s.loadDone)
		ticker := time.NewTicker(10 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				c.loadMeter.CompareAndSwap(meter, nil)
				meter.flush(w)
				return
			case <-ticker.C:
				meter.flush(w)
			}
		}
	}()
}
