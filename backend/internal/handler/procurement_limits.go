package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/gin-gonic/gin"
)

var (
	goods16688 = regexp.MustCompile(`^https://www\.16688\.(?:com\.cn|store)/goods/(G[0-9]{1,24})$`)
	goodsWZYP  = regexp.MustCompile(`^https://wzyp\.cn/item/([a-zA-Z0-9]{1,32})$`)
)

type purchaseLimits struct {
	Minimum int  `json:"minimum"`
	Maximum *int `json:"maximum"`
}

// Only query a public goods detail endpoint. The supplied link is never fetched.
func (h *WorkspaceHandler) ProcurementLimits(c *gin.Context) {
	link := c.Query("url")
	if h.offers == nil || (!goods16688.MatchString(link) && !goodsWZYP.MatchString(link)) {
		response.BadRequest(c, "Unsupported item link")
		return
	}
	f, key := h.offers, "limits:"+link
	result, err, _ := f.requests.Do(key, func() (any, error) {
		if v, ok := f.pages.Get(key); ok {
			return v, nil
		}
		ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Second)
		defer cancel()
		limits, err := f.lookupLimits(ctx, link)
		if err == nil {
			f.pages.Set(key, limits, 30*time.Second)
		}
		return limits, err
	})
	if err != nil {
		response.Success(c, gin.H{"unavailable": true})
		return
	}
	response.Success(c, result)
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
	body, _ := json.Marshal(params)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return purchaseLimits{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "Sub2API-Lite/0.2.30 (personal item viewer)")
	res, err := f.client.Do(req)
	if err != nil {
		return purchaseLimits{}, err
	}
	defer res.Body.Close()
	var item struct {
		Code int `json:"code"`
		Data *struct {
			Min    int    `json:"limit_quantity"`
			Stock  *int   `json:"stock_available_quantity"`
			Status string `json:"stock_available_status"`
			Extend struct {
				Min   int  `json:"limit_count"`
				Stock *int `json:"stock_count"`
			} `json:"extend"`
		} `json:"data"`
	}
	if res.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(res.Body, 2<<20)).Decode(&item) != nil || item.Code != 1 || item.Data == nil {
		return purchaseLimits{}, errors.New("item details unavailable")
	}
	info := item.Data
	limits := purchaseLimits{Minimum: max(1, info.Min), Maximum: info.Stock}
	if goodsWZYP.MatchString(link) {
		limits.Minimum, limits.Maximum = max(1, info.Extend.Min), info.Extend.Stock
	} else if info.Status == "out" {
		limits.Maximum = new(int)
	} else if info.Stock != nil && *info.Stock <= 0 {
		// This store hides exact stock for some available goods.
		limits.Maximum = nil
	}
	return limits, nil
}
