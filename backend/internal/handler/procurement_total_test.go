package handler

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestProcurementTotalByQuantityAndChannel(t *testing.T) {
	t.Setenv("LITE_PRICEAI_PROXY", "")
	for _, tc := range []struct {
		link, detail, methods, quote, fee string
		total                             int64
	}{
		{"https://wzyp.cn/item/abc", `{"code":1,"data":{"user":{"token":"public-store-identifier"},"price":"6.50","extend":{"stock_count":79}}}`,
			`{"code":1,"data":[{"id":1,"code":"AlipayPc"},{"id":2,"code":"WeixinNative"}]}`,
			`{"code":1,"data":{"original_amount":19.5,"fee":0.59,"fee_payer":1,"total_amount":20.09}}`, "0.59", 2009},
		{"https://www.16688.com.cn/goods/G123", `{"code":1,"data":{"shop_no":"S321","price":6.48,"stock_available_quantity":180}}`,
			`{"code":1,"data":{"list":[{"id":1,"paytype":{"code":"alipay"}},{"id":2,"paytype":{"code":"wxpay"}}]}}`,
			`{"code":1,"data":{"quantity":3,"goods_total_amount":19.44,"fee":0.5443,"fee_payer":1,"total_amount":19.98}}`, "0.5443", 1998},
	} {
		f := newProcurementFeed()
		var calls atomic.Int32
		f.merchant.Transport = offerTransport(func(r *http.Request) (*http.Response, error) {
			var body string
			switch r.URL.Path {
			case "/shopApi/goods/detail", "/shopApi/Shop/goodsInfo":
				body = tc.detail
			case "/shopApi/payment/list", "/shopApi/Shop/getUserChannel":
				body = tc.methods
			case "/shopApi/payment/quotePrice", "/shopApi/Shop/getGoodsPrice":
				calls.Add(1)
				var payload map[string]any
				if json.NewDecoder(r.Body).Decode(&payload) != nil || payload["quantity"] != float64(3) || (payload["channel_id"] != float64(1) && payload["channel_id"] != float64(2)) || payload["contact"] != nil {
					t.Error("bad public quote request")
				}
				body = tc.quote
			default:
				t.Error("unexpected request")
				return &http.Response{StatusCode: 400, Body: http.NoBody}, nil
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
		})
		for _, method := range []string{"alipay", "wechat", "alipay"} {
			c := merchantChoice{method, 3}
			s, _ := f.lookupSnapshot(tc.link, true, false, false, c)
			require.Eventually(t, func() bool { s, _ = f.lookupSnapshot(tc.link, true, true, false, c); return !s.Pending }, time.Second, time.Millisecond)
			require.NotNil(t, s.Estimate)
			require.Equal(t, tc.total, s.Estimate.Total)
			require.Equal(t, tc.fee, s.Estimate.Fee)
			require.Equal(t, method, s.Estimate.Method)
			require.True(t, *s.Estimate.BuyerFee)
			raw, _ := json.Marshal(s)
			require.NotContains(t, string(raw), "public-store-identifier")
			require.NotContains(t, string(raw), "S321")
			p := map[string]any{"currency": "CNY", "lookup_trace": s.Trace, "method": method}
			f.attachStoreQuote(p, tc.link, 3)
			require.Equal(t, tc.total, p["store_estimate"].(*merchantTotal).Total)
			p = map[string]any{"currency": "CNY", "lookup_trace": s.Trace, "method": method}
			f.attachStoreQuote(p, tc.link, 4)
			require.Nil(t, p["store_estimate"])
		}
		require.Equal(t, int32(2), calls.Load())
	}
}

func TestProcurementSlowRequestBeyondFiveSeconds(t *testing.T) {
	t.Setenv("LITE_PRICEAI_PROXY", "")
	f := newProcurementFeed()
	f.merchant.Transport = offerTransport(func(r *http.Request) (*http.Response, error) {
		select {
		case <-r.Context().Done():
			return nil, r.Context().Err()
		case <-time.After(5500 * time.Millisecond):
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"code":1,"data":{"stock_available_quantity":9,"price":2.55}}`))}, nil
	})
	link := "https://www.16688.com.cn/goods/G321"
	s, _ := f.lookupSnapshot(link, false, false, false)
	require.True(t, s.Pending)
	require.Eventually(t, func() bool { s, _ = f.lookupSnapshot(link, false, true, false); return !s.Pending }, 9*time.Second, 25*time.Millisecond)
	require.Equal(t, "ready", s.Stock.State)
	require.Equal(t, int64(255), *s.Price)
	require.Equal(t, 1, s.Stock.Attempt)
}
