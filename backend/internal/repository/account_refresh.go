package repository

import (
	"context"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

var _ service.AccountRefreshRepository = (*accountRepository)(nil)

func (r *accountRepository) RefreshSettings(ctx context.Context) (s service.AccountRefreshSettings, err error) {
	rows, err := r.sql.QueryContext(ctx, `SELECT enabled, interval_minutes FROM account_refresh_config WHERE id=1`)
	if err != nil {
		return s, err
	}
	defer rows.Close()
	if rows.Next() {
		err = rows.Scan(&s.Enabled, &s.IntervalMinutes)
	}
	if err == nil {
		err = rows.Err()
	}
	return
}

func (r *accountRepository) SetRefreshSettings(ctx context.Context, s service.AccountRefreshSettings) error {
	_, err := r.sql.ExecContext(ctx, `UPDATE account_refresh_config SET enabled=$1, interval_minutes=$2 WHERE id=1`,
		s.Enabled, s.IntervalMinutes)
	return err
}

// One due account at a time. The per-account deadline follows the most recent
// authentication check or actual usage. The global start gap spreads simultaneous
// deadlines (initial setup, restarts and manual refreshes) across the interval.
// Recheck timestamps after acquiring the account lock in case another read won.
func (r *accountRepository) ClaimQuotaRefresh(ctx context.Context) (int64, time.Duration, error) {
	rows, err := r.sql.QueryContext(ctx, `WITH cfg AS MATERIALIZED (
 SELECT last_started_at, make_interval(mins=>interval_minutes) AS period
 FROM account_refresh_config WHERE id=1 AND enabled FOR UPDATE
), pool AS (
 SELECT a.id,a.auth_checked_at,a.last_used_at,a.quota_retry_at,c.last_started_at,c.period,
        greatest(greatest(a.auth_checked_at,a.last_used_at)+c.period,a.quota_retry_at,'epoch'::timestamptz) AS due_at,
        count(*) OVER () AS n
 FROM cfg c JOIN accounts a ON a.deleted_at IS NULL AND a.platform='openai' AND a.type='oauth'
 WHERE a.parent_account_id IS NULL AND NOT EXISTS(SELECT FROM lite_upstream_deletions d WHERE d.account_id=a.id) AND (a.extra->>'synthetic_ui_test') IS DISTINCT FROM 'true'
), candidate AS (
 SELECT *, greatest(due_at,last_started_at+period/n::double precision) AS ready_at
 FROM pool ORDER BY due_at,id LIMIT 1
), claimed AS (
 UPDATE accounts a SET quota_retry_at=now()+interval '30 seconds'
 FROM candidate d WHERE d.ready_at<=now() AND a.id=d.id AND a.deleted_at IS NULL
 AND a.auth_checked_at IS NOT DISTINCT FROM d.auth_checked_at
 AND a.last_used_at IS NOT DISTINCT FROM d.last_used_at
 AND a.quota_retry_at IS NOT DISTINCT FROM d.quota_retry_at
 RETURNING a.id
), started AS (
 UPDATE account_refresh_config SET last_started_at=now()
 WHERE id=1 AND EXISTS (SELECT 1 FROM claimed)
)
SELECT coalesce((SELECT id FROM claimed),0),
       coalesce((SELECT extract(epoch FROM ready_at-now()) FROM candidate),5)`)
	if err != nil {
		return 0, 0, err
	}
	defer rows.Close()
	var id int64
	var wait float64
	if rows.Next() {
		if err := rows.Scan(&id, &wait); err != nil {
			return 0, 0, err
		}
	}
	return id, time.Duration(min(5., max(0.1, wait)) * float64(time.Second)), rows.Err()
}
