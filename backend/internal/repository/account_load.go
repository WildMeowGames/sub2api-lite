package repository

import (
	"context"
	"encoding/json"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

func (r *accountRepository) SaveAccountLoad(ctx context.Context, started time.Time, minutes []service.AccountLoadMinute) error {
	raw, err := json.Marshal(minutes)
	if err != nil {
		return err
	}
	_, err = r.sql.ExecContext(ctx, `INSERT INTO lite_account_load(account_id,minute,started_at,peak,starts,busy_ms,levels_ms)
 SELECT account_id,minute,$1,peak,starts,busy_ms,levels_ms FROM jsonb_to_recordset($2::jsonb)
 AS v(account_id bigint,minute timestamptz,peak integer,starts integer,busy_ms bigint,levels_ms jsonb)
 ON CONFLICT(account_id,minute,started_at) DO UPDATE SET peak=excluded.peak,starts=excluded.starts,
 busy_ms=excluded.busy_ms,levels_ms=excluded.levels_ms
 WHERE lite_account_load.busy_ms<=excluded.busy_ms AND lite_account_load.starts<=excluded.starts
 AND (lite_account_load.busy_ms,lite_account_load.starts,lite_account_load.peak,lite_account_load.levels_ms)
 IS DISTINCT FROM (excluded.busy_ms,excluded.starts,excluded.peak,excluded.levels_ms)`, started, string(raw))
	return err
}
