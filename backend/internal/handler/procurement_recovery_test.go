package handler

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

type marketMemory struct {
	mu  sync.Mutex
	row service.LiteMarketRead
}

func (m *marketMemory) MarketReads(context.Context) ([]service.LiteMarketRead, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return []service.LiteMarketRead{m.row}, nil
}
func (m *marketMemory) SaveMarketRead(_ context.Context, row service.LiteMarketRead) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if row.Revision > m.row.Revision {
		m.row = row
	}
	return nil
}

func marketFixture(t *testing.T, link string, saved savedLookup) *marketMemory {
	t.Helper()
	raw, err := json.Marshal(saved)
	require.NoError(t, err)
	return &marketMemory{row: service.LiteMarketRead{Link: link, Revision: 1, ExpiresAt: time.Now().Add(time.Minute), Snapshot: raw}}
}

func TestProcurementResumeQuoteWithoutBrowser(t *testing.T) {
	t.Setenv("LITE_PRICEAI_PROXY", "")
	link := "https://www.16688.com.cn/goods/G123"
	trace := uuid.NewString()
	now := time.Now()
	wait := now.Add(120 * time.Millisecond)
	first, second := merchantChoice{"alipay", 3}, merchantChoice{"wechat", 2}
	ready := merchantProgress{State: "ready", Attempt: 1}
	store := marketFixture(t, link, savedLookup{Result: merchantSnapshot{Trace: trace, Stock: ready, Payment: ready, PriceCheck: ready, CheckedAt: &now,
		purchaseLimits: purchaseLimits{Minimum: 1, Methods: []string{"alipay", "wechat"}}}, Checkout: true, Want: second,
		Completed: now, Shop16688: "S321", Channels: map[string]int64{"wechat": 2, "alipay": 1},
		Estimates: []savedEstimate{{first, ready, &merchantTotal{Total: 2005, Fee: "0.546"}}, {second, merchantProgress{State: "retrying", Attempt: 1, RetryAt: &wait}, nil}}})
	var calls atomic.Int32
	transport := offerTransport(func(req *http.Request) (*http.Response, error) {
		calls.Add(1)
		var body map[string]any
		if req.URL.Path != "/shopApi/payment/quotePrice" || time.Now().Before(wait) ||
			json.NewDecoder(req.Body).Decode(&body) != nil || body["quantity"] != float64(2) || body["channel_id"] != float64(2) || body["shop_no"] != "S321" {
			t.Error("unexpected request during recovery")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"code":1,"data":{"quantity":2,"total_amount":13.36,"fee":0.36}}`))}, nil
	})
	f := newProcurementFeed()
	f.checkpoints, f.merchant.Transport = store, transport
	f.restoreLookups()
	// No poll or browser request before the checkpoint reaches completion.
	require.Eventually(t, func() bool {
		rows, _ := store.MarketReads(context.Background())
		return strings.Contains(string(rows[0].Snapshot), `"total":1336`)
	}, 2*time.Second, 5*time.Millisecond)
	after := newProcurementFeed()
	after.checkpoints, after.merchant.Transport = store, transport
	after.restoreLookups()
	for c, total := range map[merchantChoice]int64{first: 2005, second: 1336} {
		s, ok := after.lookupSnapshot(link, true, true, false, c)
		require.True(t, ok)
		require.Equal(t, trace, s.Trace)
		require.NotNil(t, s.Estimate)
		require.Equal(t, total, s.Estimate.Total)
		if c == second {
			require.Equal(t, 2, s.Estimate.Progress.Attempt)
		}
		p := map[string]any{"lookup_trace": trace, "method": c.Method, "currency": "CNY"}
		after.attachStoreQuote(p, link, c.Quantity)
		require.Equal(t, total, p["store_estimate"].(*merchantTotal).Total)
	}
	require.Equal(t, int32(1), calls.Load())
}

func TestProcurementRecoveryBoundaries(t *testing.T) {
	t.Setenv("LITE_PRICEAI_PROXY", "")
	link := "https://wzyp.cn/item/example"
	for _, test := range []string{"challenge", "exhausted", "later", "expired", "payment"} {
		t.Run(test, func(t *testing.T) {
			f := newProcurementFeed()
			until := time.Now().Add(time.Hour)
			s := merchantSnapshot{Pending: true, Trace: uuid.NewString(), Stock: merchantProgress{State: "checking", Attempt: 3}, Payment: merchantProgress{State: "waiting"}}
			switch test {
			case "challenge":
				s.Stock = merchantProgress{State: "failed", Reason: "verification_required", Attempt: 1}
			case "later":
				s.Stock = merchantProgress{State: "failed", Reason: "throttled", Attempt: 1, RetryAt: &until}
			case "payment":
				s.Stock = merchantProgress{State: "ready", Attempt: 1}
				s.Payment = merchantProgress{State: "checking", Attempt: 1}
			}
			store := marketFixture(t, link, savedLookup{Result: s, Checkout: true})
			if test == "expired" {
				store.row.ExpiresAt = time.Now().Add(-time.Second)
			}
			f.checkpoints = store
			var calls atomic.Int32
			f.merchant.Transport = offerTransport(func(req *http.Request) (*http.Response, error) {
				calls.Add(1)
				body := `{"code":1,"data":{"user":{"token":"shop-identifier-not-for-storage"},"price":6.5}}`
				if req.URL.Path == "/shopApi/Shop/getUserChannel" {
					body = `{"code":1,"data":[{"code":"AlipayPc","id":1}]}`
				} else if req.URL.Path != "/shopApi/Shop/goodsInfo" {
					t.Error("unexpected request")
				}
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
			})
			f.restoreLookups()
			if test == "expired" {
				_, found := f.pages.Get("item:" + link)
				require.False(t, found)
				return
			}
			require.Eventually(t, func() bool { f.lookupMu.Lock(); defer f.lookupMu.Unlock(); return f.lookups == 0 }, time.Second, time.Millisecond)
			result, _ := f.lookupSnapshot(link, true, true, false)
			require.False(t, result.Pending)
			if test == "payment" {
				require.Equal(t, "ready", result.Payment.State)
				require.Equal(t, 2, result.Payment.Attempt)
				require.Equal(t, int32(2), calls.Load())
				rows, _ := store.MarketReads(context.Background())
				require.NotContains(t, string(rows[0].Snapshot), "shop-identifier-not-for-storage")
			} else {
				if test == "later" {
					retry, _ := f.lookupSnapshot(link, true, false, true)
					require.False(t, retry.Pending)
				}
				require.Equal(t, "failed", result.Stock.State)
				require.Zero(t, calls.Load())
			}
		})
	}
}
