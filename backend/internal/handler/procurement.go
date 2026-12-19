package handler

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strconv"
	"sync/atomic"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/httpclient"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	cache "github.com/patrickmn/go-cache"
	"golang.org/x/sync/singleflight"
)

const (
	procurementPageSize       = 30
	procurementMaxOffset      = 300
	defaultProcurementMinutes = 10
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
	IntervalMinutes int                `json:"intervalMinutes"`
	ObservedAt      time.Time          `json:"observedAt"`
	HistoryFailed   bool               `json:"historyFailed,omitempty"`
	Offers          []procurementOffer `json:"offers"`
	Total           int                `json:"total"`
	GeneratedAt     string             `json:"generatedAt"`
	Degraded        bool               `json:"degraded"`
}

type procurementFeed struct {
	minutes  atomic.Int64
	changed  chan struct{}
	history  service.ProcurementPrices
	journal  service.LiteActivityWriter
	client   *http.Client
	pages    *cache.Cache
	requests singleflight.Group
}

func newProcurementFeed(history service.ProcurementPrices) *procurementFeed {
	client, err := httpclient.GetClient(httpclient.Options{
		ProxyURL: os.Getenv("LITE_PRICEAI_PROXY"),
		Timeout:  12 * time.Second,
	})
	if err != nil {
		// A bad optional proxy should only affect the procurement page.
		return nil
	}
	feed := &procurementFeed{
		client: &http.Client{
			Transport: client.Transport, Timeout: client.Timeout,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
		history: history,
		pages:   cache.New(cache.NoExpiration, time.Minute),
		changed: make(chan struct{}, 1),
	}
	feed.minutes.Store(defaultProcurementMinutes)
	return feed
}

func (f *procurementFeed) interval() time.Duration {
	return time.Duration(f.minutes.Load()) * time.Minute
}

func (h *WorkspaceHandler) ProcurementSettings(c *gin.Context) {
	minutes, err := h.repo.ProcurementInterval(c.Request.Context())
	if err != nil {
		response.InternalError(c, "无法读取行情采集间隔")
		return
	}
	response.Success(c, gin.H{"interval_minutes": minutes})
}

func (h *WorkspaceHandler) SetProcurementSettings(c *gin.Context) {
	var input struct {
		Minutes int `json:"interval_minutes" binding:"min=1,max=1440"`
	}
	if c.ShouldBindJSON(&input) != nil {
		response.BadRequest(c, "采集间隔须为 1 到 1440 分钟的整数")
		return
	}
	if err := h.repo.SetProcurementInterval(c.Request.Context(), input.Minutes); err != nil {
		response.InternalError(c, "无法保存行情采集间隔")
		return
	}
	if f := h.offers; f != nil && f.minutes.Swap(int64(input.Minutes)) != int64(input.Minutes) {
		select {
		case f.changed <- struct{}{}:
		default:
		}
	}
	response.Success(c, input)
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

	key := procurementKey(product, offset)
	if offset > 0 {
		h.offers.pages.Set("viewed:"+key, true, 24*time.Hour)
	}
	page, err := h.offers.load(c.Request.Context(), product, offset, c.Query("refresh") == "1")
	switch {
	case errors.Is(err, errPriceLimited):
		response.Error(c, http.StatusTooManyRequests, err.Error())
	case err != nil:
		response.Error(c, http.StatusBadGateway, "Unable to load PriceAI offers")
	default:
		result := *page
		result.IntervalMinutes = int(h.offers.minutes.Load())
		response.Success(c, result)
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
					saved := time.Now()
					if err := f.record(ctx, product, offset, fresh); err != nil {
						service.RecordLiteActivity(f.journal, service.LiteActivity{Scope: "market", Step: "market_trend", Outcome: "failed", Reason: "storage", Info: service.LiteActivityInfo{Source: product, Offset: offset, DurationMS: time.Since(saved).Milliseconds()}})
						fresh.HistoryFailed = true
						log.Printf("[Procurement] record %s: %v", key, err)
					}
					f.pages.Set(key, fresh, f.interval()+15*time.Second)
					f.pages.Set("last:"+key, fresh, 3*f.interval())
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

func (f *procurementFeed) record(ctx context.Context, product string, offset int, page *procurementPage) error {
	if f.history == nil {
		return nil
	}
	quotes := make([]service.PriceQuote, 0, len(page.Offers))
	for _, o := range page.Offers {
		if o.URL == "" {
			continue
		}
		merchant := o.SourceID
		if merchant == "" {
			merchant = o.URL
		}
		if o.StockCount != nil && *o.StockCount < 0 {
			o.StockCount = nil
		}
		available := o.EffectiveStatus == "available" || (o.EffectiveStatus == "" && (o.Status == "in_stock" || o.Status == "low_stock"))
		available = available && o.Status != "out_of_stock" && (o.StockCount == nil || *o.StockCount > 0)
		if o.MinOrderQuantity != nil && o.StockCount != nil && *o.StockCount < *o.MinOrderQuantity {
			available = false
		}
		quotes = append(quotes, service.PriceQuote{URL: o.URL, Merchant: merchant, Price: o.Price,
			Currency: o.Currency, Stock: o.StockCount, Available: available})
	}
	if len(quotes) == 0 {
		return nil
	}
	saveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 4*time.Second)
	defer cancel()
	return f.history.RecordQuotes(saveCtx, product, offset, page.ObservedAt, int(f.minutes.Load()), quotes)
}

// Start after Wire has successfully built the application. A single worker
// services both products and stops before the shared database is closed.
func (h *WorkspaceHandler) StartProcurement() func() {
	if h == nil || h.offers == nil || h.offers.history == nil {
		return func() {}
	}
	f := h.offers
	configCtx, stop := context.WithTimeout(context.Background(), 3*time.Second)
	minutes, err := f.history.ProcurementInterval(configCtx)
	stop()
	if err == nil && minutes >= 1 && minutes <= 1440 {
		f.minutes.Store(int64(minutes))
	} else {
		log.Printf("[Procurement] using default interval: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(f.interval())
		defer ticker.Stop()
		f.refresh(ctx)
		for {
			select {
			case <-ctx.Done():
				return
			case <-f.changed:
				ticker.Reset(f.interval())
			case <-ticker.C:
				f.refresh(ctx)
			}
		}
	}()
	return func() { cancel(); <-done }
}

func (f *procurementFeed) refresh(ctx context.Context) {
	// Refresh the two main pages first, then only pages actually viewed.
	for offset := 0; offset <= procurementMaxOffset; offset += procurementPageSize {
		for _, product := range []string{"chatgpt-plus", "openai-phone-verification"} {
			if ctx.Err() != nil {
				return
			}
			if offset > 0 {
				if _, viewed := f.pages.Get("viewed:" + procurementKey(product, offset)); !viewed {
					continue
				}
			}
			if _, err := f.load(ctx, product, offset, true); err != nil && ctx.Err() == nil {
				log.Printf("[Procurement] refresh %s page %d: %v", product, offset, err)
			}
		}
	}
}

func (h *WorkspaceHandler) ProcurementHistory(c *gin.Context) {
	product := c.Query("product")
	if _, ok := procurementEndpoints[product]; !ok {
		response.BadRequest(c, "Invalid procurement product")
		return
	}
	until := time.Now()
	since := until.Add(-7 * 24 * time.Hour)
	if c.Query("from") != "" || c.Query("to") != "" {
		start, es := time.Parse(time.RFC3339, c.Query("from"))
		end, ee := time.Parse(time.RFC3339, c.Query("to"))
		if es != nil || ee != nil || !start.Before(end) {
			response.BadRequest(c, "Invalid history range")
			return
		}
		since, until = start, end
	} else if raw := c.Query("hours"); raw != "" {
		hours, _ := strconv.Atoi(raw)
		if hours != 1 && hours != 6 && hours != 24 && hours != 168 {
			response.BadRequest(c, "Invalid history range")
			return
		}
		since = until.Add(-time.Duration(hours) * time.Hour)
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 8*time.Second)
	defer cancel()
	var result any
	var err error
	if link := c.Query("url"); link != "" {
		result, err = h.repo.PriceHistory(ctx, product, link, since, until)
	} else {
		result, err = h.repo.MarketHistory(ctx, product, since, until)
	}
	if err != nil {
		log.Printf("[Procurement] history: %v", err)
		response.InternalError(c, "Unable to read price history")
		return
	}
	response.Success(c, result)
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
