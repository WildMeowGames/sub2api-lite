package handler

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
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

func TestProcurementTrend(t *testing.T) {
	t.Setenv("LITE_PRICEAI_PROXY", "")
	h := NewWorkspaceHandler(nil, nil, nil, nil)
	calls := 0
	h.offers.client.Transport = offerTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		require.Equal(t, "https://data.priceai.cc", r.URL.Scheme+"://"+r.URL.Host)
		require.Contains(t, []string{"/site/card-price-trends/v1/products/chatgpt-plus.json", "/site/card-price-trends/v1/products/openai-phone-verification.json"}, r.URL.Path)
		require.Empty(t, r.URL.RawQuery)
		require.Empty(t, r.Header.Get("Cookie"))
		require.Empty(t, r.Header.Get("Authorization"))
		body := `{"sampledAt":"2026-12-17T12:00:00Z","dates":["2026-12-16","2026-12-17"],"scopes":{"all":[{"tag":"","lowest":[99,99],"average":[99,99]}],"platform":[{"tag":"","lowest":[0.93,0.96],"average":[0.96,1.04]},{"tag":"account_unverified","lowest":[null,3.69],"average":[null,3.698]}]}}`
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	get := func(product string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest("GET", "/procurement/trend?product="+product+"&url=ignored", nil)
		c.Request.Header.Set("Cookie", "local=true")
		c.Request.Header.Set("Authorization", "local")
		h.ProcurementTrend(c)
		return w
	}
	require.Equal(t, 400, get("unknown").Code)
	plus := get("chatgpt-plus")
	require.Equal(t, 200, plus.Code)
	require.Contains(t, plus.Body.String(), `"average":[null,3.698]`)
	require.Contains(t, plus.Body.String(), `"lowest":[null,3.69]`)
	require.Equal(t, plus.Body.String(), get("chatgpt-plus").Body.String())
	require.Contains(t, get("openai-phone-verification").Body.String(), `"lowest":[0.93,0.96]`)
	require.Equal(t, 2, calls)
	for _, body := range []string{`{"scopes":{"platform":[{"tag":""}]}}`, `{"sampledAt":"2026-12-17T12:00:00Z","dates":["2026-12-17"],"scopes":{"platform":[{"tag":"account_unverified","lowest":[1],"average":[]}]}}`} {
		h.offers.pages.Flush()
		h.offers.client.Transport = offerTransport(func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
		})
		require.Equal(t, 502, get("chatgpt-plus").Code)
	}
}

func TestProcurementLimits(t *testing.T) {
	t.Setenv("LITE_PRICEAI_PROXY", "")
	f := newProcurementFeed()
	f.merchant.Transport = offerTransport(func(r *http.Request) (*http.Response, error) {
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

func TestProcurementCheckout(t *testing.T) {
	t.Setenv("LITE_PRICEAI_PROXY", "")
	h := NewWorkspaceHandler(nil, nil, nil, nil)
	var paths []string
	h.offers.merchant.Transport = offerTransport(func(r *http.Request) (*http.Response, error) {
		paths = append(paths, r.URL.Path)
		assert.Equal(t, "https://www.16688.com.cn", r.URL.Scheme+"://"+r.URL.Host)
		assert.Empty(t, r.Header.Get("Cookie"))
		assert.Empty(t, r.Header.Get("Authorization"))
		payload, err := io.ReadAll(r.Body)
		assert.NoError(t, err)
		var body string
		switch r.URL.Path {
		case "/shopApi/goods/detail":
			assert.JSONEq(t, `{"goods_no":"G123"}`, string(payload))
			body = `{"code":1,"data":{"shop_no":"S321","price":3.55,"limit_quantity":2,"stock_available_quantity":9}}`
		case "/shopApi/payment/list":
			assert.JSONEq(t, `{"shop_no":"S321","goods_no":"G123"}`, string(payload))
			body = `{"code":1,"data":{"list":[{"paytype":{"code":"alipay"}},{"paytype":{"code":"wxpay"}},{"paytype":{"code":"wxpay"}},{"paytype":{"code":"other"}}]}}`
		default:
			t.Errorf("unexpected call: %s", r.URL.Path)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	get := func(checkout string) string {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest("GET", "/procurement/limits?url=https://www.16688.com.cn/goods/G123&checkout="+checkout, nil)
		h.ProcurementLimits(c)
		require.Equal(t, 200, w.Code)
		return w.Body.String()
	}
	require.Contains(t, get("0"), `"pending":true`)
	require.Eventually(t, func() bool { return strings.Contains(get("0&poll=1"), `"pending":false`) }, time.Second, time.Millisecond)
	require.Len(t, paths, 1)
	require.Contains(t, get("1"), `"pending":true`)
	require.Eventually(t, func() bool { return strings.Contains(get("1&poll=1"), `"pending":false`) }, time.Second, time.Millisecond)
	response := get("1")
	require.Contains(t, response, `"methods":["alipay","wechat"]`)
	require.Contains(t, response, `"unit_price":355`)
	require.NotContains(t, response, "S321")
	require.Equal(t, response, get("1"))
	require.Len(t, paths, 2)
}

type testMerchantJournal struct{ events []service.LiteActivity }

func (j *testMerchantJournal) AddActivity(_ context.Context, a service.LiteActivity) error {
	j.events = append(j.events, a)
	return nil
}

func TestProcurementDetachedSlowMerchant(t *testing.T) {
	t.Setenv("LITE_PRICEAI_PROXY", "")
	h := NewWorkspaceHandler(nil, nil, nil, nil)
	f := h.offers
	f.retryDelay = [2]time.Duration{time.Millisecond, time.Millisecond}
	log := new(testMerchantJournal)
	f.journal = log
	link := "https://www.16688.com.cn/goods/G123"
	var detail, pay atomic.Int32
	release := make(chan struct{})
	f.merchant.Transport = offerTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path == "/shopApi/goods/detail" {
			detail.Add(1)
			select {
			case <-release:
			case <-r.Context().Done():
				return nil, r.Context().Err()
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"code":1,"data":{"shop_no":"S321","price":"3.55","limit_quantity":2,"stock_available_quantity":9}}`))}, nil
		}
		if pay.Add(1) <= 3 {
			return nil, errors.New("temporary failure must-not-leak")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"code":1,"data":{"list":[{"paytype":{"code":"alipay"}}]}}`))}, nil
	})
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	ctx, cancel := context.WithCancel(context.Background())
	c.Request = httptest.NewRequest("GET", "/procurement/limits?url="+link, nil).WithContext(ctx)
	h.ProcurementLimits(c)
	cancel()
	require.Contains(t, w.Body.String(), `"pending":true`)
	for i := 0; i < 12; i++ {
		s, ok := f.lookupSnapshot(link, true, false, false)
		require.True(t, ok && s.Pending)
	}
	close(release)
	var last merchantSnapshot
	wait := func() {
		require.Eventually(t, func() bool { last, _ = f.lookupSnapshot(link, true, true, false); return !last.Pending }, time.Second, time.Millisecond)
	}
	wait()
	require.Equal(t, "failed", last.Payment.State)
	require.Equal(t, int64(355), *last.Price)
	require.Equal(t, 9, *last.Maximum)
	require.Equal(t, int32(3), pay.Load())
	require.Equal(t, int32(1), detail.Load())
	require.Equal(t, "ready", last.Stock.State)
	require.Equal(t, 3, last.Payment.Attempt)
	require.Equal(t, "network", last.Payment.Reason)
	f.lookupSnapshot(link, true, false, true)
	wait()
	require.Equal(t, []string{"alipay"}, last.Methods)
	require.Equal(t, int32(4), pay.Load())
	require.Equal(t, int32(1), detail.Load())
	require.Len(t, log.events, 8)
	for _, ev := range log.events {
		require.Equal(t, last.Trace, ev.Trace)
	}
	raw, _ := json.Marshal(log.events)
	require.NotContains(t, string(raw), "must-not-leak")
}

func TestProcurementMerchantBadNetworkRecovery(t *testing.T) {
	t.Setenv("LITE_PRICEAI_PROXY", "")
	f := newProcurementFeed()
	f.retryDelay = [2]time.Duration{time.Millisecond, time.Millisecond}
	link := "https://wzyp.cn/item/b1ezx5"
	var calls atomic.Int32
	f.merchant.Transport = offerTransport(func(r *http.Request) (*http.Response, error) {
		switch calls.Add(1) {
		case 1:
			return nil, context.DeadlineExceeded
		case 2:
			return &http.Response{StatusCode: 503, Body: http.NoBody}, nil
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"code":1,"data":{"real_price":"6.50","extend":{"limit_count":2}}}`))}, nil
	})
	s, _ := f.lookupSnapshot(link, true, false, false)
	require.True(t, s.Pending)
	require.Eventually(t, func() bool { s, _ = f.lookupSnapshot(link, true, true, false); return !s.Pending }, time.Second, time.Millisecond)
	require.Equal(t, "hidden", s.Stock.State)
	require.Nil(t, s.Maximum)
	require.Equal(t, 2, s.Minimum)
	require.Equal(t, int64(650), *s.Price)
	require.Equal(t, "manual", s.Payment.State)
	require.Equal(t, 3, s.Stock.Attempt)
	require.Equal(t, int32(3), calls.Load())
}

func TestProcurementMerchantRateLimitAndChallenge(t *testing.T) {
	for _, status := range []int{403, 429} {
		t.Setenv("LITE_PRICEAI_PROXY", "")
		f := newProcurementFeed()
		link := "https://www.16688.com.cn/goods/G123"
		var calls atomic.Int32
		f.merchant.Transport = offerTransport(func(r *http.Request) (*http.Response, error) {
			calls.Add(1)
			return &http.Response{StatusCode: status, Header: http.Header{"Retry-After": {"120"}}, Body: http.NoBody}, nil
		})
		f.lookupSnapshot(link, true, false, false)
		var last merchantSnapshot
		require.Eventually(t, func() bool { last, _ = f.lookupSnapshot(link, true, true, false); return !last.Pending }, time.Second, time.Millisecond)
		require.Equal(t, "failed", last.Stock.State)
		require.Equal(t, "blocked", last.Payment.State)
		require.Nil(t, last.Maximum)
		if status == 429 {
			require.NotNil(t, last.Stock.RetryAt)
			next, _ := f.lookupSnapshot(link, true, false, true)
			require.False(t, next.Pending)
		}
		require.Equal(t, int32(1), calls.Load())
	}
}

func TestProcurementVerificationPageIsNotStockOrZeroPrice(t *testing.T) {
	t.Setenv("LITE_PRICEAI_PROXY", "")
	for _, status := range []int{200, 403} {
		f := newProcurementFeed()
		log := new(testMerchantJournal)
		f.journal = log
		var calls atomic.Int32
		f.merchant.Transport = offerTransport(func(r *http.Request) (*http.Response, error) {
			calls.Add(1)
			html := " \n<!DOCTYPE html><html><script>showCaptcha('private-challenge')</script></html>"
			return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(html))}, nil
		})
		link := "https://wzyp.cn/item/DEMO"
		f.lookupSnapshot(link, true, false, false)
		var result merchantSnapshot
		require.Eventually(t, func() bool {
			result, _ = f.lookupSnapshot(link, true, true, false)
			return !result.Pending
		}, time.Second, time.Millisecond)
		require.Equal(t, "verification_required", result.Stock.Reason)
		require.Nil(t, result.Price)
		require.Nil(t, result.Maximum)
		require.Nil(t, result.Estimate)
		require.Equal(t, int32(1), calls.Load())
		require.Len(t, log.events, 2)
		require.Equal(t, "verification_required", log.events[1].Reason)
		require.Equal(t, status, log.events[1].Info.Status)
		raw, _ := json.Marshal(log.events)
		require.NotContains(t, string(raw), "private-challenge")
	}
}
