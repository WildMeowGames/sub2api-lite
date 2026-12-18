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
	"sync"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/httpclient"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	cache "github.com/patrickmn/go-cache"
	"golang.org/x/sync/singleflight"
)

const (
	procurementPageSize  = 30
	procurementMaxOffset = 300
	procurementInterval  = 5 * time.Minute
)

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
	ObservedAt  time.Time          `json:"observedAt"`
	Offers      []procurementOffer `json:"offers"`
	Total       int                `json:"total"`
	GeneratedAt string             `json:"generatedAt"`
	Degraded    bool               `json:"degraded"`
}

type procurementFeed struct {
	client      *http.Client
	pages       *cache.Cache
	requests    singleflight.Group
	merchant    *http.Client
	lookupMu    sync.Mutex
	lookups     int
	slots       chan struct{}
	retryDelay  [2]time.Duration
	journal     service.LiteActivityWriter
	checkpoints service.LiteMarketStore
	revision    int64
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
	goods, err := httpclient.GetClient(httpclient.Options{
		// Buyer information and checkout traffic are independent of the quote feed.
		ProxyURL: os.Getenv("LITE_MERCHANT_PROXY"), HandshakeTimeout: 20 * time.Second, Timeout: 45 * time.Second,
	})
	if err != nil {
		return nil
	}
	return &procurementFeed{
		merchant: &http.Client{Transport: goods.Transport, Timeout: goods.Timeout, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
		slots:    make(chan struct{}, 6), retryDelay: [2]time.Duration{2 * time.Second, 8 * time.Second},
		client: &http.Client{
			Transport: client.Transport, Timeout: client.Timeout,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
		pages: cache.New(procurementInterval, time.Minute),
	}
}

var errPriceLimited = errors.New("PriceAI rate limited")

func (h *WorkspaceHandler) ProcurementOffers(c *gin.Context) {
	product := c.DefaultQuery("product", "chatgpt-plus")
	_, ok := procurementEndpoints[product]
	if !ok {
		response.BadRequest(c, "Invalid procurement product")
		return
	}
	offset, err := strconv.Atoi(c.DefaultQuery("offset", "0"))
	if err != nil || offset < 0 || offset > procurementMaxOffset || offset%procurementPageSize != 0 {
		response.BadRequest(c, "Invalid offer offset")
		return
	}
	if h.offers == nil {
		response.Error(c, http.StatusServiceUnavailable, "Invalid LITE_PRICEAI_PROXY")
		return
	}

	page, err := h.offers.load(c.Request.Context(), product, offset, c.Query("refresh") == "1")
	switch {
	case errors.Is(err, errPriceLimited):
		response.Error(c, http.StatusTooManyRequests, err.Error())
	case err != nil:
		response.Error(c, http.StatusBadGateway, "Unable to load PriceAI offers")
	default:
		response.Success(c, page)
	}
}

func procurementKey(product string, offset int) string {
	return product + ":" + strconv.Itoa(offset)
}

func (f *procurementFeed) load(ctx context.Context, product string, offset int, force bool) (*procurementPage, error) {
	key := procurementKey(product, offset)
	if !force {
		if cached, ok := f.pages.Get(key); ok {
			return cached.(*procurementPage), nil
		}
	}
	page, err, _ := f.requests.Do(key, func() (any, error) {
		if !force {
			if cached, ok := f.pages.Get(key); ok {
				return cached, nil
			}
		}
		fetchErr := errPriceLimited
		if _, limited := f.pages.Get("limited"); !limited {
			var fresh *procurementPage
			endpoint := fmt.Sprintf(procurementEndpoints[product], procurementPageSize, offset)
			start := time.Now()
			fresh, fetchErr = f.fetch(ctx, endpoint)
			f.recordMarketRead("market_offers", product, offset, start, fetchErr, fresh != nil && fresh.Degraded)
			if fetchErr == nil {
				fresh.ObservedAt = time.Now().UTC().Truncate(time.Microsecond)
				if !fresh.Degraded {
					f.pages.SetDefault(key, fresh)
					f.pages.Set("last:"+key, fresh, 15*time.Minute)
				} else {
					f.pages.Set(key, fresh, time.Minute)
				}
				return fresh, nil
			}
		}
		if last, ok := f.pages.Get("last:" + key); ok {
			fallback := *last.(*procurementPage)
			fallback.Degraded = true
			f.pages.Set(key, &fallback, time.Minute)
			return &fallback, nil
		}
		return nil, fetchErr
	})
	if err != nil {
		return nil, err
	}
	return page.(*procurementPage), nil
}

// PriceAI uses scopes.platform when independent stores are excluded.
// The offer feed and trend must refer to exactly the same product and tag.
type priceTrendSeries struct {
	Tag     string     `json:"tag"`
	Lowest  []*float64 `json:"lowest"`
	Average []*float64 `json:"average"`
}

type priceTrend struct {
	SampledAt time.Time `json:"sampledAt"`
	Dates     []string  `json:"dates"`
	priceTrendSeries
}

func (h *WorkspaceHandler) ProcurementTrend(c *gin.Context) {
	product := c.Query("product")
	if _, ok := procurementEndpoints[product]; !ok {
		response.BadRequest(c, "Invalid procurement product")
		return
	}
	if h.offers == nil {
		response.Error(c, http.StatusServiceUnavailable, "Invalid LITE_PRICEAI_PROXY")
		return
	}
	f := h.offers
	key := "trend:" + product
	trend, err, _ := f.requests.Do(key, func() (any, error) {
		if cached, ok := f.pages.Get(key); ok {
			return cached, nil
		}
		start := time.Now()
		result, err := f.fetchTrend(c.Request.Context(), product)
		f.recordMarketRead("market_trend", product, 0, start, err, false)
		if err != nil {
			return nil, err
		}
		f.pages.SetDefault(key, result)
		return result, nil
	})
	if err != nil {
		response.Error(c, http.StatusBadGateway, "Unable to load PriceAI price trend")
		return
	}
	response.Success(c, trend)
}

func (f *procurementFeed) fetchTrend(ctx context.Context, product string) (*priceTrend, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://data.priceai.cc/site/card-price-trends/v1/products/"+product+".json", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	res, err := f.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("PriceAI trend HTTP %d", res.StatusCode)
	}
	var feed struct {
		SampledAt time.Time `json:"sampledAt"`
		Dates     []string  `json:"dates"`
		Scopes    struct {
			Platform []priceTrendSeries `json:"platform"`
		} `json:"scopes"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&feed); err != nil {
		return nil, err
	}
	tag := ""
	if product == "chatgpt-plus" {
		tag = "account_unverified"
	}
	for _, series := range feed.Scopes.Platform {
		if series.Tag != tag {
			continue
		}
		n := len(feed.Dates)
		if n == 0 || n != len(series.Lowest) || n != len(series.Average) || feed.SampledAt.IsZero() {
			break
		}
		return &priceTrend{SampledAt: feed.SampledAt, Dates: feed.Dates, priceTrendSeries: series}, nil
	}
	return nil, errors.New("PriceAI trend series missing or inconsistent")
}

// Only the fixed catalog URL is sent upstream, without console credentials.
func (f *procurementFeed) fetch(ctx context.Context, endpoint string) (*procurementPage, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "Sub2API-Lite/0.2.30 (personal price tracker)")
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

func (f *procurementFeed) recordMarketRead(step, product string, offset int, start time.Time, err error, partial bool) {
	a := service.LiteActivity{Scope: "market", Step: step, Outcome: "ok", Info: service.LiteActivityInfo{Source: product, DurationMS: time.Since(start).Milliseconds(), Offset: offset}}
	if err != nil {
		a.Outcome = "failed"
		switch {
		case errors.Is(err, errPriceLimited):
			a.Reason = "throttled"
		case errors.Is(err, context.DeadlineExceeded):
			a.Reason = "timeout"
		case errors.Is(err, context.Canceled):
			a.Reason = "cancelled"
		default:
			a.Reason = "upstream"
		}
	} else if partial {
		a.Outcome = "attention"
		a.Reason = "partial_feed"
	}
	service.RecordLiteActivity(f.journal, a)
}
