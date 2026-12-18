package handler

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/repository"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type cashierMock struct {
	service.PersonalRepository
	draft         json.RawMessage
	trade, sealed string
	rejected      bool
}

func (s *cashierMock) StartCashier(_ context.Context, _ string, draft json.RawMessage) (int64, bool, error) {
	if s.draft != nil {
		return 7, false, nil
	}
	s.draft = draft
	return 7, true, nil
}
func (s *cashierMock) FinishCashier(_ context.Context, _, trade, sealed string, rejected bool) error {
	s.trade, s.sealed, s.rejected = trade, sealed, rejected
	return nil
}
func (s *cashierMock) CashierURL(context.Context, int64) (string, error) { return s.sealed, nil }

func mockShopJSON(s string) (*http.Response, error) {
	return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(s))}, nil
}

func TestProcurementCashier(t *testing.T) {
	t.Setenv("LITE_MERCHANT_PROXY", "")
	t.Setenv("LITE_PRICEAI_PROXY", "")
	cfg := &config.Config{}
	cfg.Totp.EncryptionKey = strings.Repeat("39", 32)
	cipher, err := repository.NewAESEncryptor(cfg)
	require.NoError(t, err)
	secret, err := cipher.Encrypt(`{"contact":"buyer-test","password":"local-test"}`)
	require.NoError(t, err)
	const link = "https://wzyp.cn/item/example"
	for _, scenario := range []string{"ready", "unknown", "rejected", "browser", "price", "badurl"} {
		t.Run(scenario, func(t *testing.T) {
			repo := &cashierMock{}
			h := NewWorkspaceHandler(nil, repo, &profileSettings{value: secret}, cipher)
			h.offers.client.Transport = offerTransport(func(r *http.Request) (*http.Response, error) {
				return mockShopJSON(`{"offers":[{"id":"a","url":"https://wzyp.cn/item/example","sourceId":"shop","sourceName":"Example","currency":"CNY","sourceTitle":"Test","stockCount":2,"price":6.70}],"total":1}`)
			})
			attempts := 0
			h.offers.merchant.Transport = offerTransport(func(r *http.Request) (*http.Response, error) {
				require.Equal(t, "wzyp.cn", r.URL.Host)
				b, _ := io.ReadAll(r.Body)
				if r.URL.Path != "/shopApi/Pay/order" {
					require.NotContains(t, string(b), "buyer-test")
					require.NotContains(t, string(b), "local-test")
				}
				switch r.URL.Path {
				case "/shopApi/Shop/goodsInfo":
					if scenario == "browser" {
						return mockShopJSON("<html>安全验证</html>")
					}
					return mockShopJSON(`{"code":1,"data":{"goods_type":"card","price":"6.50","contact_format":"any","user":{"token":"store"},"extend":{"query_password_status":1,"stock_count":2}}}`)
				case "/shopApi/Shop/getUserChannel":
					return mockShopJSON(`{"code":1,"data":[{"id":21,"paytype":{"code":"alipay"}}]}`)
				case "/shopApi/Shop/getGoodsPrice":
					if scenario == "price" {
						return mockShopJSON(`{"code":1,"data":{"total_amount":"6.71"}}`)
					}
					return mockShopJSON(`{"code":1,"data":{"total_amount":"6.70","quantity":1,"fee":"0.195","fee_payer":1}}`)
				case "/shopApi/Pay/order":
					require.NotEmpty(t, repo.draft)
					attempts++
					require.Contains(t, string(b), `"contact":"buyer-test"`)
					require.Contains(t, string(b), `"query_password":"local-test"`)
					require.Contains(t, string(b), `"channel_id":21`)
					switch scenario {
					case "unknown":
						return nil, errors.New("connection closed")
					case "rejected":
						return mockShopJSON(`{"code":0,"data":null}`)
					case "badurl":
						return mockShopJSON(`{"code":1,"data":{"trade_no":"trade7","payurl":"javascript:danger"}}`)
					}
					return mockShopJSON(`{"code":1,"data":{"trade_no":"trade7","total_amount":"6.70","payurl":"https://pay.example.com/payment"}}`)
				}
				t.Fatal("unexpected route")
				return nil, nil
			})
			buy := func() string {
				input := cashierRequest{Request: "828c0f39-0a80-40e3-9b95-d5a3fbfe3ef2", Link: link, Offer: "a", Source: "shop", Product: "phone", Unit: 670, Limit: 670, merchantChoice: merchantChoice{Method: "alipay", Quantity: 1}}
				body, _ := json.Marshal(input)
				w := httptest.NewRecorder()
				c, _ := gin.CreateTestContext(w)
				c.Request = httptest.NewRequest("POST", "/procurement/cashier", strings.NewReader(string(body)))
				c.Request.Header.Set("Content-Type", "application/json")
				c.Request.Header.Set("X-Lite-Console", "1")
				h.OpenCashier(c)
				require.Equal(t, 200, w.Code, w.Body.String())
				require.Equal(t, "no-store", w.Header().Get("Cache-Control"))
				return w.Body.String()
			}
			result := buy()
			state := scenario
			if scenario == "badurl" {
				state = "unknown"
			}
			require.Contains(t, result, `"state":"`+state+`"`)
			for _, key := range []string{"buyer-test", "local-test", "pay.example.com"} {
				require.NotContains(t, string(repo.draft), key)
				require.NotContains(t, repo.sealed, key)
			}
			if scenario == "price" {
				require.Empty(t, repo.draft)
				require.Zero(t, attempts)
				return
			}
			require.Contains(t, buy(), `"state":"existing"`)
			if scenario == "browser" {
				require.Zero(t, attempts)
				return
			}
			require.Equal(t, 1, attempts)
			if scenario == "ready" {
				require.Equal(t, "trade7", repo.trade)
				require.Equal(t, "https://pay.example.com/payment", h.readCashier(repo.sealed).URL)
			} else {
				require.Empty(t, repo.sealed)
			}
			require.Equal(t, scenario == "rejected", repo.rejected)
		})
	}
}

func TestProcurementWZYPResult(t *testing.T) {
	o := service.CashierOrder{ID: 7, Trade: "trade7", Link: "https://wzyp.cn/item/example", Platform: "wzyp", Quantity: 1}
	cfg := &config.Config{}
	cfg.Totp.EncryptionKey = strings.Repeat("38", 32)
	cipher, err := repository.NewAESEncryptor(cfg)
	require.NoError(t, err)
	h := &WorkspaceHandler{cipher: cipher, offers: &procurementFeed{merchant: &http.Client{}}}
	calls := 0
	h.offers.merchant.Transport = offerTransport(func(r *http.Request) (*http.Response, error) {
		b, _ := io.ReadAll(r.Body)
		calls++
		switch r.URL.Path {
		case "/shopApi/Pay/query":
			require.JSONEq(t, `{"trade_no":"trade7"}`, string(b))
			if calls == 1 {
				return mockShopJSON(`{"code":0}`)
			}
			return mockShopJSON(`{"code":1}`)
		case "/shopApi/Order/info":
			require.JSONEq(t, `{"trade_no":"trade7","dump":1}`, string(b))
			return mockShopJSON(`{"code":1,"data":{"trade_no":"trade7","status":1,"total_amount":"6.70","quantity":1,"fee":"0.195","response":{"cards":["private content"]}}}`)
		}
		t.Fatal("unexpected request")
		return nil, nil
	})
	var event service.LiteActivity
	state, receipt, err := h.readPayment(context.Background(), o, &event)
	require.NoError(t, err)
	require.Equal(t, "pending", state)
	require.Empty(t, receipt)
	require.Equal(t, 1, calls)
	state, receipt, err = h.readPayment(context.Background(), o, &event)
	require.NoError(t, err)
	require.Equal(t, 3, calls)
	require.Equal(t, "paid", state)
	require.JSONEq(t, `{"merchant_order":"trade7","payment_state":"paid","page_amount":670,"payment_fee":"0.195","quantity":1,"delivered":1}`, string(receipt))
	info, _ := json.Marshal(event)
	require.NotContains(t, string(info), "private content")
	for _, raw := range []string{`{"trade_no":"other","status":1}`, `{"trade_no":"trade7","status":5}`, `{"trade_no":"trade7","status":1,"quantity":3}`, `{"trade_no":"trade7","status":1,"goods":{"goods_key":"other"}}`, `{"trade_no":"trade7","status":1,"refund_amount":"1.0"}`} {
		state, receipt, err = receiptFromStore(o, json.RawMessage(raw), &event)
		require.Error(t, err)
		require.Equal(t, "received", state)
		require.Empty(t, receipt)
	}
	for _, link := range []string{"http://pay.example.com/pay", "https://user:pass@pay.example.com/", "https://127.0.0.1/", "https://localhost/", "https://pay.example.com:80/", "javascript:alert(1)"} {
		require.False(t, allowedCashier(link))
	}
}
