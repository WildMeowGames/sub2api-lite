package service

import (
	"context"
	"time"
)

type ProcurementPrices interface {
	ProcurementInterval(ctx context.Context) (int, error)
	SetProcurementInterval(ctx context.Context, minutes int) error
	RecordQuotes(ctx context.Context, product string, offset int, at time.Time, minutes int, quotes []PriceQuote) error
	PriceHistory(ctx context.Context, product, url string, since, until time.Time) ([]PricePoint, error)
	MarketHistory(ctx context.Context, product string, since, until time.Time) ([]MarketPoint, error)
}

type PriceQuote struct {
	URL       string   `json:"url"`
	Merchant  string   `json:"merchant"`
	Price     *float64 `json:"price"`
	Currency  string   `json:"currency"`
	Stock     *int     `json:"stock"`
	Available bool     `json:"available"`
}

type PricePoint struct {
	Minutes   int       `json:"interval_minutes"`
	At        time.Time `json:"at"`
	Price     *float64  `json:"price"`
	Currency  string    `json:"currency"`
	Stock     *int      `json:"stock"`
	Available bool      `json:"available"`
}

type MarketPoint struct {
	Minutes      int       `json:"interval_minutes"`
	Stock        *int64    `json:"stock"`
	StockSamples int       `json:"stock_samples"`
	At           time.Time `json:"at"`
	Samples      int       `json:"samples"`
	Shops        int       `json:"shops"`
	Low          *float64  `json:"low"`
	Median       *float64  `json:"median"`
	Up           int       `json:"up"`
	Down         int       `json:"down"`
	Flat         int       `json:"flat"`
}
