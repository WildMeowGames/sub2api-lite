package repository

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

func (r *personalRepository) ProcurementInterval(ctx context.Context) (int, error) {
	var minutes int
	err := r.db.QueryRowContext(ctx, `SELECT value::int FROM settings WHERE key='procurement_interval_minutes'`).Scan(&minutes)
	return minutes, err
}

func (r *personalRepository) SetProcurementInterval(ctx context.Context, minutes int) error {
	_, err := r.db.ExecContext(ctx, `INSERT INTO settings (key,value,updated_at) VALUES ('procurement_interval_minutes',$1::int::text,now())
		ON CONFLICT (key) DO UPDATE SET value=excluded.value,updated_at=excluded.updated_at`, minutes)
	return err
}

func (r *personalRepository) RecordQuotes(ctx context.Context, product string, offset int, at time.Time, minutes int, quotes []service.PriceQuote) error {
	data, err := json.Marshal(quotes)
	if err != nil {
		return err
	}
	_, err = r.db.ExecContext(ctx, `INSERT INTO procurement_prices
        (product, page_offset, recorded_at, interval_minutes, url, merchant, price, currency, stock, available)
        SELECT $1, $2, $3, $4, url, merchant, price, currency, stock, available
        FROM jsonb_to_recordset($5::jsonb) AS q(url text, merchant text, price numeric, currency text, stock integer, available boolean)
        ON CONFLICT DO NOTHING`, product, offset, at, minutes, string(data))
	return err
}

func (r *personalRepository) PriceHistory(ctx context.Context, product, url string, since, until time.Time) ([]service.PricePoint, error) {
	// PriceAI alternates the two public domains for the same 16688 goods ID.
	// Preserve both original links on disk and include earlier observations.
	const primary, alternate = "https://www.16688.com.cn/goods/", "https://www.16688.store/goods/"
	other := url
	if id, ok := strings.CutPrefix(url, primary); ok {
		other = alternate + id
	} else if id, ok := strings.CutPrefix(url, alternate); ok {
		other = primary + id
	}
	rows, err := r.db.QueryContext(ctx, `SELECT recorded_at, interval_minutes, price, currency, stock, available
        FROM procurement_prices WHERE product=$1 AND url IN ($2,$4) AND recorded_at >= $3 AND recorded_at < $5
        ORDER BY recorded_at`, product, url, since, other, until)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []service.PricePoint{}
	for rows.Next() {
		var p service.PricePoint
		if err := rows.Scan(&p.At, &p.Minutes, &p.Price, &p.Currency, &p.Stock, &p.Available); err != nil {
			return nil, err
		}
		result = append(result, p)
	}
	return result, rows.Err()
}

// Use the same first-page sample at every tick. Loading additional pages
// must never move the market median. Compare only vendors present in both samples.
func (r *personalRepository) MarketHistory(ctx context.Context, product string, since, until time.Time) ([]service.MarketPoint, error) {
	rows, err := r.db.QueryContext(ctx, `WITH shops AS (
        SELECT recorded_at, merchant, max(interval_minutes) AS minutes, count(*) AS n,
            sum(stock) FILTER (WHERE stock >= 0) AS stock,
            count(*) FILTER (WHERE stock >= 0) AS stock_samples,
            min(price) FILTER (WHERE available AND price > 0 AND currency='CNY') AS price
        FROM procurement_prices
        WHERE product=$1 AND page_offset=0 AND recorded_at >= $2 AND recorded_at < $3
        GROUP BY recorded_at, merchant
    ), ticks AS (
        SELECT recorded_at, lag(recorded_at) OVER (ORDER BY recorded_at) AS prev
        FROM shops GROUP BY recorded_at
    )
    SELECT t.recorded_at, max(s.minutes), sum(s.n), count(s.price), min(s.price),
        percentile_cont(0.5) WITHIN GROUP (ORDER BY s.price::double precision),
        count(*) FILTER (WHERE s.price > p.price), count(*) FILTER (WHERE s.price < p.price),
        count(*) FILTER (WHERE s.price = p.price), sum(s.stock), sum(s.stock_samples)
    FROM ticks t JOIN shops s ON s.recorded_at=t.recorded_at
    LEFT JOIN shops p ON p.recorded_at=t.prev AND s.merchant=p.merchant
    GROUP BY t.recorded_at ORDER BY t.recorded_at`, product, since, until)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []service.MarketPoint{}
	for rows.Next() {
		var p service.MarketPoint
		if err := rows.Scan(&p.At, &p.Minutes, &p.Samples, &p.Shops, &p.Low, &p.Median, &p.Up, &p.Down, &p.Flat, &p.Stock, &p.StockSamples); err != nil {
			return nil, err
		}
		result = append(result, p)
	}
	return result, rows.Err()
}
