package handler

import (
	"context"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type offerTransport func(*http.Request) (*http.Response, error)

func (fn offerTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return fn(req)
}

func TestProcurementOffers(t *testing.T) {
	t.Setenv("LITE_PRICEAI_PROXY", "")
	h := NewWorkspaceHandler(nil, nil, nil, nil)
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

type quoteRecorder struct {
	service.ProcurementPrices
	saved  []string
	stocks []*int
}

func (r *quoteRecorder) RecordQuotes(ctx context.Context, product string, offset int, at time.Time, quotes []service.PriceQuote) error {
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

func TestProcurementLimits(t *testing.T) {
	t.Setenv("LITE_PRICEAI_PROXY", "")
	f := newProcurementFeed(nil)
	f.client.Transport = offerTransport(func(r *http.Request) (*http.Response, error) {
		body := `{"code":1,"data":{"limit_quantity":3,"stock_available_quantity":9}}`
		if r.URL.Host == "wzyp.cn" {
			body = `{"code":1,"data":{"extend":{"limit_count":2,"stock_count":4}}}`
		}
		require.Equal(t, http.MethodPost, r.Method)
		require.Empty(t, r.Header.Get("Authorization"))
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	for _, tc := range []struct {
		link     string
		min, max int
	}{{"https://www.16688.com.cn/goods/G123", 3, 9}, {"https://www.16688.store/goods/G123", 3, 9}, {"https://wzyp.cn/item/c9q4z0", 2, 4}} {
		v, err := f.lookupLimits(context.Background(), tc.link)
		require.NoError(t, err)
		require.Equal(t, tc.min, v.Minimum)
		require.Equal(t, tc.max, *v.Maximum)
	}
	_, err := f.lookupLimits(context.Background(), "https://wzyp.cn.evil.test/item/c9q4z0")
	require.Error(t, err)
}
