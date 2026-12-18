package repository

import (
	"context"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

// Network workers take snapshots under a short lock and write after releasing
// it. A late write from another channel must not replace a newer snapshot.
func (r *personalRepository) SaveMarketRead(ctx context.Context, in service.LiteMarketRead) error {
	_, err := r.db.ExecContext(ctx, `WITH prune AS (
		DELETE FROM lite_market_lookups WHERE expires_at <= now() AND link <> $1
	)
	INSERT INTO lite_market_lookups(link,revision,expires_at,snapshot) VALUES($1,$2,$3,$4)
	ON CONFLICT(link) DO UPDATE SET revision=excluded.revision, expires_at=excluded.expires_at,
		snapshot=excluded.snapshot WHERE excluded.revision > lite_market_lookups.revision`,
		in.Link, in.Revision, in.ExpiresAt, string(in.Snapshot))
	return err
}

func (r *personalRepository) MarketReads(ctx context.Context) ([]service.LiteMarketRead, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT link,revision,expires_at,snapshot FROM lite_market_lookups
		WHERE expires_at > now() ORDER BY revision DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []service.LiteMarketRead
	for rows.Next() {
		var item service.LiteMarketRead
		if err := rows.Scan(&item.Link, &item.Revision, &item.ExpiresAt, &item.Snapshot); err != nil {
			return nil, err
		}
		result = append(result, item)
	}
	return result, rows.Err()
}
