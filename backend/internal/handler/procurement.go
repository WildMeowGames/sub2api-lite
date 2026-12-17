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
	ObservedAt    time.Time          `json:"observedAt"`
	HistoryFailed bool               `json:"historyFailed,omitempty"`
	Offers        []procurementOffer `json:"offers"`
	Total         int                `json:"total"`
	GeneratedAt   string             `json:"generatedAt"`
	Degraded      bool               `json:"degraded"`
}

type procurementFeed struct {
	history  service.ProcurementPrices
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
	return &procurementFeed{
		client: &http.Client{
			Transport: client.Transport, Timeout: client.Timeout,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
		history: history,
		pages:   cache.New(procurementInterval+15*time.Second, time.Minute),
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
			fresh, fetchErr = f.fetch(ctx, endpoint)
			if fetchErr == nil {
				fresh.ObservedAt = time.Now().UTC().Truncate(time.Microsecond)
				if !fresh.Degraded {
					if err := f.record(ctx, product, offset, fresh); err != nil {
						fresh.HistoryFailed = true
						log.Printf("[Procurement] record %s: %v", key, err)
					}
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
		available := o.EffectiveStatus == "available" || (o.EffectiveStatus == "" && o.Status == "in_stock")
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
	return f.history.RecordQuotes(saveCtx, product, offset, page.ObservedAt, quotes)
}

// Start after Wire has successfully built the application. A single worker
// services both products and stops before the shared database is closed.
func (h *WorkspaceHandler) StartProcurement() func() {
	if h == nil || h.offers == nil {
		return func() {}
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(procurementInterval)
		defer ticker.Stop()
		for {
			h.offers.refresh(ctx)
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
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
	hours, _ := strconv.Atoi(c.DefaultQuery("hours", "24"))
	if _, ok := procurementEndpoints[product]; !ok || (hours != 1 && hours != 6 && hours != 24 && hours != 168) {
		response.BadRequest(c, "Invalid product or history range")
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 8*time.Second)
	defer cancel()
	since := time.Now().Add(-time.Duration(hours) * time.Hour)
	var result any
	var err error
	if link := c.Query("url"); link != "" {
		result, err = h.repo.PriceHistory(ctx, product, link, since)
	} else {
		result, err = h.repo.MarketHistory(ctx, product, since)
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
