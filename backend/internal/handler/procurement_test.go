package handler

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type offerTransport func(*http.Request) (*http.Response, error)

func (fn offerTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return fn(req)
}

func TestProcurementOffers(t *testing.T) {
	t.Setenv("LITE_PRICEAI_PROXY", "")
	h := NewWorkspaceHandler(nil, nil, nil)
	calls := 0
	h.offers.client.Transport = offerTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		require.Equal(t, "https://priceai.cc", r.URL.Scheme+"://"+r.URL.Host)
		if r.URL.Path == "/api/products/openai-phone-verification/offers" {
			require.Equal(t, "limit=30&offset=0&collectors=third_party", r.URL.RawQuery)
			body := `{"offers":[{"id":"phone","sourceId":"s1","price":1}],"total":1}`
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
		}
		require.Equal(t, "/api/products/chatgpt-plus/offers", r.URL.Path)
		require.Equal(t, "account_unverified", r.URL.Query().Get("tags"))
		require.Equal(t, "third_party", r.URL.Query().Get("collectors"))
		require.Equal(t, "30", r.URL.Query().Get("limit"))
		require.Contains(t, r.UserAgent(), "Sub2API-Lite")
		require.Empty(t, r.Header.Get("Authorization"))
		require.Empty(t, r.Header.Get("Cookie"))
		if r.URL.Query().Get("offset") == "30" {
			return &http.Response{StatusCode: 429, Body: http.NoBody, Header: http.Header{"Retry-After": {"120"}}}, nil
		}
		body := `{"offers":[{"id":"one","sourceId":"s1","price":3.8,"stockCount":null,"private":"unused"}],"total":70,"limited":true}`
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	get := func(query string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest("GET", "/procurement/offers"+query, nil)
		c.Request.Header.Set("Authorization", "local-only")
		c.Request.Header.Set("Cookie", "session=local")
		h.ProcurementOffers(c)
		return w
	}
	for _, offset := range []string{"-30", "abc", "3"} {
		require.Equal(t, 400, get("?offset="+offset).Code)
	}
	page := get("?tags=other&collectors=all&limit=200")
	require.Equal(t, 200, page.Code)
	require.Contains(t, page.Body.String(), `"sourceId":"s1"`)
	require.Contains(t, page.Body.String(), `"stockCount":null`)
	require.NotContains(t, page.Body.String(), "unused")
	require.Equal(t, 400, get("?product=unknown").Code)
	phone := get("?product=openai-phone-verification&tags=account_unverified")
	require.Equal(t, 200, phone.Code)
	require.Contains(t, phone.Body.String(), `"id":"phone"`)
	require.Equal(t, page.Body.String(), get("?product=chatgpt-plus&offset=0").Body.String())
	require.Equal(t, phone.Body.String(), get("?product=openai-phone-verification").Body.String())
	require.Equal(t, 2, calls)
	require.Equal(t, 429, get("?offset=30").Code)
	require.Equal(t, 429, get("?offset=60").Code)
	require.Contains(t, get("").Body.String(), `"degraded":false`)
	h.offers.pages.Delete("chatgpt-plus:0")
	h.offers.pages.Delete("openai-phone-verification:0")
	fallback := get("")
	require.Equal(t, 200, fallback.Code)
	require.Contains(t, fallback.Body.String(), `"degraded":true`)
	require.Contains(t, fallback.Body.String(), `"id":"one"`)
	phoneFallback := get("?product=openai-phone-verification")
	require.Contains(t, phoneFallback.Body.String(), `"degraded":true`)
	require.Contains(t, phoneFallback.Body.String(), `"id":"phone"`)
	require.Equal(t, 3, calls)
}

type historyStub struct {
	service.PersonalRepository
	since, until time.Time
	link         string
}

func (s *historyStub) MarketHistory(_ context.Context, _ string, since, until time.Time) ([]service.MarketPoint, error) {
	s.since, s.until = since, until
	return []service.MarketPoint{}, nil
}

func (s *historyStub) PriceHistory(_ context.Context, _, link string, since, until time.Time) ([]service.PricePoint, error) {
	s.since, s.until, s.link = since, until, link
	return []service.PricePoint{}, nil
}

func TestProcurementHistoryRange(t *testing.T) {
	store := &historyStub{}
	h := NewWorkspaceHandler(nil, store, nil)
	query := func(q string) int {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodGet, "/procurement/history?product=chatgpt-plus&"+q, nil)
		h.ProcurementHistory(c)
		return w.Code
	}
	for _, q := range []string{"from=bad", "to=2026-10-31T16:00:00Z", "from=2026-10-31T16:00:00Z&to=2026-10-31T16:00:00Z", "from=2026-10-31T16:00:00Z&to=2026-09-30T16:00:00Z"} {
		require.Equal(t, http.StatusBadRequest, query(q))
	}
	for _, suffix := range []string{"", "&url=https://example.org/item"} {
		store.since, store.until = time.Time{}, time.Time{}
		require.Equal(t, http.StatusOK, query("from=2026-09-30T16:00:00.000Z&to=2026-10-31T16:00:00.000Z"+suffix))
		require.Equal(t, "2026-09-30T16:00:00Z", store.since.Format(time.RFC3339))
		require.Equal(t, "2026-10-31T16:00:00Z", store.until.Format(time.RFC3339))
	}
	require.Equal(t, "https://example.org/item", store.link)
	require.Equal(t, http.StatusOK, query("hours=6"))
	require.Equal(t, 6*time.Hour, store.until.Sub(store.since))
}

type quoteRecorder struct {
	service.ProcurementPrices
	saved  []string
	stocks []*int
}

func (r *quoteRecorder) RecordQuotes(ctx context.Context, product string, offset int, at time.Time, minutes int, quotes []service.PriceQuote) error {
	r.saved = append(r.saved, product+":"+quotes[0].URL)
	r.stocks = append(r.stocks, quotes[0].Stock)
	return nil
}

func TestProcurementSnapshots(t *testing.T) {
	t.Setenv("LITE_PRICEAI_PROXY", "")
	store := &quoteRecorder{}
	feed := newProcurementFeed(store)
	status := http.StatusOK
	stock := "9"
	feed.client.Transport = offerTransport(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(`{"offers":[{"url":"https://example.com/1","price":3.5,"stockCount":` + stock + `}],"total":1}`))}, nil
	})
	ctx := context.Background()
	feed.refresh(ctx)
	require.Equal(t, []string{"chatgpt-plus:https://example.com/1", "openai-phone-verification:https://example.com/1"}, store.saved)
	stock = "0"
	for _, force := range []bool{false, true} {
		_, err := feed.load(ctx, "chatgpt-plus", 0, force)
		require.NoError(t, err)
	}
	require.Len(t, store.saved, 3)
	require.Equal(t, 9, *store.stocks[0])
	require.Equal(t, 0, *store.stocks[2])
	stock = "null"
	_, err := feed.load(ctx, "chatgpt-plus", 0, true)
	require.NoError(t, err)
	require.Len(t, store.saved, 4)
	require.Nil(t, store.stocks[3])
	status = 503
	page, err := feed.load(ctx, "chatgpt-plus", 0, true)
	require.NoError(t, err)
	require.True(t, page.Degraded)
	require.Len(t, store.saved, 4)
}

type procurementSettingsStub struct {
	service.PersonalRepository
	minutes int
}

func (s *procurementSettingsStub) ProcurementInterval(context.Context) (int, error) {
	return s.minutes, nil
}
func (s *procurementSettingsStub) SetProcurementInterval(_ context.Context, minutes int) error {
	s.minutes = minutes
	return nil
}

func TestProcurementIntervalSettings(t *testing.T) {
	t.Setenv("LITE_PRICEAI_PROXY", "")
	store := &procurementSettingsStub{minutes: 10}
	h := NewWorkspaceHandler(nil, store, nil)
	require.Equal(t, 10*time.Minute, h.offers.interval())
	save := func(value string) int {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest("PUT", "/procurement/settings", strings.NewReader(`{"interval_minutes":`+value+`}`))
		h.SetProcurementSettings(c)
		return w.Code
	}
	for _, invalid := range []string{"0", "-1", "1441", "1.5", "null"} {
		require.Equal(t, 400, save(invalid))
	}
	require.Equal(t, 10, store.minutes)
	require.Equal(t, 200, save("15"))
	require.Equal(t, 15*time.Minute, h.offers.interval())
	require.Len(t, h.offers.changed, 1)
	require.Equal(t, 200, save("1"))
	require.Equal(t, 1, store.minutes)
	require.Equal(t, time.Minute, h.offers.interval())
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("GET", "/procurement/settings", nil)
	h.ProcurementSettings(c)
	require.Contains(t, w.Body.String(), `"interval_minutes":1`)
}

func TestProcurementSamplingLifecycle(t *testing.T) {
	t.Setenv("LITE_PRICEAI_PROXY", "")
	store := &procurementSettingsStub{minutes: 23}
	h := NewWorkspaceHandler(nil, store, nil)
	synctest.Test(t, func(t *testing.T) {
		h.offers.changed = make(chan struct{}, 1)
		calls := 0
		h.offers.client.Transport = offerTransport(func(req *http.Request) (*http.Response, error) {
			calls++
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"offers":[],"total":0}`))}, nil
		})
		stop := h.StartProcurement()
		defer stop()
		synctest.Wait()
		require.Equal(t, 23*time.Minute, h.offers.interval())
		require.Equal(t, 2, calls)
		time.Sleep(23 * time.Minute)
		synctest.Wait()
		require.Equal(t, 4, calls)

		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest("PUT", "/procurement/settings", strings.NewReader(`{"interval_minutes":1}`))
		h.SetProcurementSettings(c)
		require.Equal(t, 200, w.Code)
		synctest.Wait()
		time.Sleep(59 * time.Second)
		require.Equal(t, 4, calls)
		time.Sleep(time.Second)
		synctest.Wait()
		require.Equal(t, 6, calls)
	})
}
