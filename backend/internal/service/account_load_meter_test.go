package service

import (
	"context"
	"errors"
	"testing"
	"time"
)

type liteLoadRecorder struct {
	fail    bool
	samples []AccountLoadMinute
}

func (r *liteLoadRecorder) SaveAccountLoad(_ context.Context, _ time.Time, m []AccountLoadMinute) error {
	if r.fail {
		return errors.New("simulated interruption")
	}
	r.samples = m
	return nil
}
func TestLiteAccountLoadBoundaries(t *testing.T) {
	now := time.Date(2026, 12, 18, 10, 1, 50, 0, time.UTC)
	m := newAccountLoadMeter(func() time.Time { return now })
	m.change(7, 1)
	now = now.Add(5 * time.Second)
	m.change(7, 1)
	now = now.Add(15 * time.Second)
	m.change(7, -1)
	now = now.Add(5 * time.Second)
	m.change(7, -1)
	w := &liteLoadRecorder{fail: true}
	m.flush(w)
	if len(m.pending) != 2 {
		t.Fatal("lost pending counters")
	}
	w.fail = false
	m.flush(w)
	if len(w.samples) != 2 || len(m.active) != 0 || len(m.pending) != 1 {
		t.Fatal("unexpected counters")
	}
	for _, b := range w.samples {
		if b.Peak != 2 || b.Levels[1] != 5000 {
			t.Fatalf("bad levels: %+v", b)
		}
		if b.Minute.Minute() == 1 && (b.Starts != 2 || b.BusyMS != 15000) {
			t.Fatalf("first: %+v", b)
		}
		if b.Minute.Minute() == 2 && (b.Starts != 0 || b.BusyMS != 25000) {
			t.Fatalf("second: %+v", b)
		}
	}
	now = now.Add(time.Minute)
	m.flush(w)
	if len(m.pending) != 0 {
		t.Fatal("closed minutes retained")
	}
}
func TestLiteAccountLoadOngoingStream(t *testing.T) {
	now := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	m := newAccountLoadMeter(func() time.Time { return now })
	w := &liteLoadRecorder{}
	m.change(99, 1)
	now = now.Add(150 * time.Second)
	m.flush(w)
	if len(w.samples) != 3 {
		t.Fatalf("missing ongoing minutes: %v", w.samples)
	}
	now = now.Add(10 * time.Second)
	m.flush(w)
	if len(w.samples) != 1 || w.samples[0].BusyMS != 40000 || w.samples[0].Starts != 0 {
		t.Fatalf("duplicate time: %v", w.samples)
	}
}
func BenchmarkLiteLoadMeter(b *testing.B) {
	m := newAccountLoadMeter(time.Now)
	b.ReportAllocs()
	for b.Loop() {
		m.change(1, 1)
		m.change(1, -1)
	}
}
