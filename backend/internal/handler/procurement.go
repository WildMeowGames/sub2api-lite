package handler

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/httpclient"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/gin-gonic/gin"
	cache "github.com/patrickmn/go-cache"
	"golang.org/x/sync/singleflight"
)

const procurementPageSize = 30

var procurementEndpoints = map[string]string{
	"chatgpt-plus":              "https://priceai.cc/api/products/chatgpt-plus/offers?limit=%d&offset=%d&tags=account_unverified&collectors=third_party",
	"openai-phone-verification": "https://priceai.cc/api/products/openai-phone-verification/offers?limit=%d&offset=%d&collectors=third_party",
}

type procurementOffer struct {
	ID                string   `json:"id"`
	SourceID          string   `json:"sourceId"`
	SourceStoreName   string   `json:"sourceStoreName"`
	SourceName        string   `json:"sourceName"`
	SourceTitle       string   `json:"sourceTitle"`
	Price             *float64 `json:"price"`
	Currency          string   `json:"currency"`
	StockCount        *int     `json:"stockCount"`
	Status            string   `json:"status"`
	EffectiveStatus   string   `json:"effectiveStatus"`
	URL               string   `json:"url"`
	ShopURL           string   `json:"shopUrl"`
	SourceUpdatedAt   string   `json:"sourceUpdatedAt"`
	CapturedAt        string   `json:"capturedAt"`
	MinOrderQuantity  *int     `json:"minOrderQuantity"`
	PlatformSalesText string   `json:"platformSalesText"`
}

type procurementPage struct {
	Offers      []procurementOffer `json:"offers"`
	Total       int                `json:"total"`
	GeneratedAt string             `json:"generatedAt"`
	Degraded    bool               `json:"degraded"`
}

type procurementFeed struct {
	client   *http.Client
	pages    *cache.Cache
	requests singleflight.Group
}

func newProcurementFeed() *procurementFeed {
	client, err := httpclient.GetClient(httpclient.Options{
		ProxyURL: os.Getenv("LITE_PRICEAI_PROXY"),
		Timeout:  12 * time.Second,
	})
	if err != nil {
		// A bad optional proxy should only affect the procurement page.
		return nil
	}
	return &procurementFeed{
		client: &http.Client{
			Transport: client.Transport, Timeout: client.Timeout,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
		pages: cache.New(30*time.Second, time.Minute),
	}
}

var errPriceLimited = errors.New("PriceAI rate limited")

func (h *WorkspaceHandler) ProcurementOffers(c *gin.Context) {
	product := c.DefaultQuery("product", "chatgpt-plus")
	endpoint, ok := procurementEndpoints[product]
	if !ok {
		response.BadRequest(c, "Invalid procurement product")
		return
	}
	offset, err := strconv.Atoi(c.DefaultQuery("offset", "0"))
	if err != nil || offset < 0 || offset%procurementPageSize != 0 {
		response.BadRequest(c, "Invalid offer offset")
		return
	}
	if h.offers == nil {
		response.Error(c, http.StatusServiceUnavailable, "Invalid LITE_PRICEAI_PROXY")
		return
	}

	key := product + ":" + strconv.Itoa(offset)
	page, err, _ := h.offers.requests.Do(key, func() (any, error) {
		if cached, ok := h.offers.pages.Get(key); ok {
			return cached, nil
		}
		fetchErr := errPriceLimited
		if _, limited := h.offers.pages.Get("limited"); !limited {
			var fresh *procurementPage
			fresh, fetchErr = h.offers.fetch(c.Request.Context(), fmt.Sprintf(endpoint, procurementPageSize, offset))
			if fetchErr == nil {
				h.offers.pages.SetDefault(key, fresh)
				h.offers.pages.Set("last:"+key, fresh, 15*time.Minute)
				return fresh, nil
			}
		}
		if last, ok := h.offers.pages.Get("last:" + key); ok {
			page := *last.(*procurementPage)
			page.Degraded = true
			return &page, nil
		}
		return nil, fetchErr
	})
	switch {
	case errors.Is(err, errPriceLimited):
		response.Error(c, http.StatusTooManyRequests, err.Error())
	case err != nil:
		response.Error(c, http.StatusBadGateway, "Unable to load PriceAI offers")
	default:
		response.Success(c, page)
	}
}

// Only the fixed catalog URL is sent upstream, without console credentials.
func (f *procurementFeed) fetch(ctx context.Context, endpoint string) (*procurementPage, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "Sub2API-Lite/0.2.30 (interactive offer viewer)")
	res, err := f.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusTooManyRequests {
		wait := time.Minute
		retry := res.Header.Get("Retry-After")
		if seconds, err := strconv.ParseInt(retry, 10, 32); err == nil && seconds > 0 {
			wait = time.Duration(seconds) * time.Second
		} else if until, err := http.ParseTime(retry); err == nil && until.After(time.Now()) {
			wait = time.Until(until)
		}
		f.pages.Set("limited", true, wait)
		return nil, errPriceLimited
	}
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("PriceAI HTTP %d", res.StatusCode)
	}
	var page procurementPage
	if err := json.NewDecoder(io.LimitReader(res.Body, 2<<20)).Decode(&page); err != nil {
		return nil, err
	}
	if page.Offers == nil || len(page.Offers) > procurementPageSize || page.Total < 0 {
		return nil, errors.New("invalid PriceAI page")
	}
	return &page, nil
}
