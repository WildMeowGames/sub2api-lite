package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var (
	goods16688 = regexp.MustCompile(`^https://www\.16688\.(?:com\.cn|store)/goods/(G[0-9]{1,24})$`)
	goodsWZYP  = regexp.MustCompile(`^https://wzyp\.cn/item/([a-zA-Z0-9]{1,32})$`)
	shop16688  = regexp.MustCompile(`^S[0-9]{1,24}$`)
)

type purchaseLimits struct {
	Minimum  int      `json:"minimum"`
	Maximum  *int     `json:"maximum"`
	Price    *int64   `json:"unit_price,omitempty"`
	Methods  []string `json:"methods,omitempty"`
	shopNo   string
	channels map[string]int64
	estimate *merchantTotal
	rules    checkoutRules
}

func (f *procurementFeed) lookupLimits(ctx context.Context, link string) (purchaseLimits, error) {
	var endpoint string
	var params map[string]string
	if m := goods16688.FindStringSubmatch(link); m != nil {
		endpoint = "https://www.16688.com.cn/shopApi/goods/detail"
		params = map[string]string{"goods_no": m[1]}
	} else if m := goodsWZYP.FindStringSubmatch(link); m != nil {
		endpoint = "https://wzyp.cn/shopApi/Shop/goodsInfo"
		params = map[string]string{"goods_key": m[1]}
	} else {
		return purchaseLimits{}, errors.New("unsupported item")
	}
	var item struct {
		Code int `json:"code"`
		Data *struct {
			DeliveryMethod int             `json:"delivery_method"`
			GoodsType      string          `json:"goods_type"`
			ContactFormat  string          `json:"contact_format"`
			ShopNo         string          `json:"shop_no"`
			Price          json.RawMessage `json:"price"`
			RealPrice      json.RawMessage `json:"real_price"`
			User           struct {
				PublicID string `json:"token"`
			} `json:"user"`
			Min    int    `json:"limit_quantity"`
			Stock  *int   `json:"stock_available_quantity"`
			Status string `json:"stock_available_status"`
			Extend struct {
				Password int               `json:"query_password_status"`
				Select   int               `json:"send_order"`
				Fields   []json.RawMessage `json:"buyer_field"`
				Min      int               `json:"limit_count"`
				Stock    *int              `json:"stock_count"`
			} `json:"extend"`
		} `json:"data"`
	}
	if err := f.publicItemRequest(ctx, endpoint, params, &item); err != nil {
		return purchaseLimits{}, err
	}
	if item.Code != 1 || item.Data == nil {
		return purchaseLimits{}, &merchantError{reason: "merchant_rejected", status: 200}
	}
	info := item.Data
	limits := purchaseLimits{Minimum: max(1, info.Min), Maximum: info.Stock, shopNo: info.ShopNo}
	limits.rules = checkoutRules{manual: info.DeliveryMethod == 3, kind: info.GoodsType, contact: info.ContactFormat,
		password: info.Extend.Password == 1, custom: info.Extend.Select == 2 || len(info.Extend.Fields) != 0}
	raw := info.Price
	if goodsWZYP.MatchString(link) && len(info.RealPrice) > 0 && string(info.RealPrice) != "null" {
		raw = info.RealPrice
	}
	if cents, ok := quoteMinor(raw); ok && cents > 0 {
		limits.Price = &cents
	}
	if goodsWZYP.MatchString(link) {
		limits.shopNo = info.User.PublicID
		limits.Minimum, limits.Maximum = max(1, info.Extend.Min), info.Extend.Stock
		if limits.Maximum != nil && *limits.Maximum < 0 {
			limits.Maximum = nil
		}
	} else if info.Status == "out" {
		limits.Maximum = new(int)
	} else if info.Stock != nil && *info.Stock <= 0 {
		// This store hides exact stock for some available goods.
		limits.Maximum = nil
	}
	return limits, nil
}

func (f *procurementFeed) publicItemRequest(ctx context.Context, endpoint string, params any, out any) error {
	return f.merchantRequest(ctx, endpoint, params, out, "")
}

func (f *procurementFeed) merchantRequest(ctx context.Context, endpoint string, params any, out any, visitor string) error {
	body, _ := json.Marshal(params)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	if visitor != "" && req.URL.Hostname() == "www.16688.com.cn" {
		req.Header.Set("visitor-key", visitor)
		req.Header.Set("visitor_key", visitor)
	}
	req.Header.Set("User-Agent", "Sub2API-Lite/0.2.30 (personal item viewer)")
	res, err := f.merchant.Do(req)
	if err != nil {
		return merchantNetworkError(err)
	}
	defer res.Body.Close()
	// Shop verification may arrive as an HTML page with status 200. Recognize
	// the response locally. Never echo the page, save its data or retry it.
	var content io.Reader = res.Body
	if res.StatusCode == http.StatusOK || res.StatusCode == http.StatusForbidden {
		prefix, err := io.ReadAll(io.LimitReader(res.Body, 32<<10))
		if err != nil {
			return merchantNetworkError(err)
		}
		if bytes.HasPrefix(bytes.TrimSpace(prefix), []byte("<")) {
			html := bytes.ToLower(prefix)
			for _, marker := range []string{"captcha", "滑动验证", "安全验证", "人机验证", "cf-chl-"} {
				if bytes.Contains(html, []byte(marker)) {
					return &merchantError{reason: "verification_required", status: res.StatusCode}
				}
			}
		}
		content = io.MultiReader(bytes.NewReader(prefix), res.Body)
	}
	if res.StatusCode != http.StatusOK {
		e := &merchantError{reason: "merchant_http", status: res.StatusCode, transient: res.StatusCode == 408 || res.StatusCode == 429 || res.StatusCode >= 500}
		if res.StatusCode == 429 || res.StatusCode == 503 {
			after := res.Header.Get("Retry-After")
			if seconds, err := strconv.ParseInt(after, 10, 32); err == nil && seconds > 0 {
				e.wait = time.Duration(seconds) * time.Second
			} else if until, err := http.ParseTime(after); err == nil && until.After(time.Now()) {
				e.wait = time.Until(until)
			}
			if res.StatusCode == 429 {
				e.reason = "throttled"
				if e.wait == 0 {
					e.wait = time.Minute
				}
			}
		}
		return e
	}
	if err := json.NewDecoder(io.LimitReader(content, 2<<20)).Decode(out); err != nil {
		var netErr net.Error
		if errors.As(err, &netErr) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, io.EOF) {
			return merchantNetworkError(err)
		}
		return &merchantError{status: 200, reason: "invalid_response"}
	}
	return nil
}

// Only product and shop identifiers go to the merchant. No buyer profile,
// payment session, login secret or local cookie is needed for this lookup.
type publicPaymentOption struct {
	ID   int64  `json:"id"`
	Code string `json:"code"`
	Type struct {
		Code string `json:"code"`
	} `json:"paytype"`
}

func (f *procurementFeed) paymentMethods(ctx context.Context, link, shop, goods string) (purchaseLimits, error) {
	var list []publicPaymentOption
	if goods16688.MatchString(link) {
		var reply struct {
			Code int `json:"code"`
			Data struct {
				List []publicPaymentOption `json:"list"`
			} `json:"data"`
		}
		params := map[string]string{"shop_no": shop, "goods_no": goods}
		if err := f.publicItemRequest(ctx, "https://www.16688.com.cn/shopApi/payment/list", params, &reply); err != nil {
			return purchaseLimits{}, err
		}
		if reply.Code == 1 {
			list = reply.Data.List
		}
	} else {
		// This public storefront identifier comes solely from the goods payload.
		// It is never a user credential and is not exported or logged.
		var reply struct {
			Code int                   `json:"code"`
			Data []publicPaymentOption `json:"data"`
		}
		if err := f.publicItemRequest(ctx, "https://wzyp.cn/shopApi/Shop/getUserChannel", map[string]string{"token": shop}, &reply); err != nil {
			return purchaseLimits{}, err
		}
		if reply.Code == 1 {
			list = reply.Data
		}
	}
	if list == nil {
		return purchaseLimits{}, &merchantError{status: 200, reason: "merchant_rejected"}
	}
	result := purchaseLimits{channels: make(map[string]int64)}
	for _, option := range list {
		code := option.Type.Code
		if code == "" {
			code = option.Code
		}
		method := map[string]string{"wxpay": "wechat", "alipay": "alipay", "alipaypc": "alipay", "weixinnative": "wechat"}[strings.ToLower(code)]
		if _, exists := result.channels[method]; method != "" && !exists {
			result.Methods = append(result.Methods, method)
			result.channels[method] = option.ID
		}
	}
	return result, nil
}

type merchantError struct {
	reason    string
	status    int
	transient bool
	wait      time.Duration
}

func (e *merchantError) Error() string { return e.reason }
func merchantNetworkError(err error) error {
	var ne net.Error
	reason := "network"
	if errors.As(err, &ne) && ne.Timeout() {
		reason = "timeout"
	}
	return &merchantError{reason: reason, transient: true}
}
