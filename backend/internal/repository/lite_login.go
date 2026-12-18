package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

func (r *accountRepository) ClaimLogin(ctx context.Context) (j service.LiteLogin, err error) {
	db, err := r.audioDatabase()
	if err != nil {
		return j, err
	}
	err = db.QueryRowContext(ctx, `WITH next AS (
 SELECT a.id,gen_random_uuid()::text AS trace FROM lite_authorizations a JOIN lite_stock u ON u.id=a.unit_id
 WHERE u.product='account' AND u.state='reserved' AND a.account_id IS NULL
 AND (a.status='login' OR (a.status='checking' AND a.lease_until<now()))
 ORDER BY a.id LIMIT 1 FOR UPDATE OF a SKIP LOCKED
 ), claimed AS (
 UPDATE lite_authorizations a SET status='checking',phase='login_start',attempts=attempts+1,
 updated_at=now(),lease_until=now()+interval '3 minutes'
 FROM next n WHERE a.id=n.id AND set_config('lite.trace_id',n.trace,true) IS NOT NULL
 RETURNING a.*,n.trace
 ) SELECT c.id,c.unit_id,u.order_id,c.attempts,c.trace,u.label,c.proposed_name,coalesce(d.sealed,'')
 FROM claimed c JOIN lite_units u ON u.id=c.unit_id LEFT JOIN lite_delivery_items d ON d.unit_id=c.unit_id`).
		Scan(&j.ID, &j.UnitID, &j.OrderID, &j.Attempt, &j.Trace, &j.Email, &j.Name, &j.Sealed)
	if errors.Is(err, sql.ErrNoRows) {
		return j, nil
	}
	return j, err
}

func (r *accountRepository) LoginProgress(ctx context.Context, j service.LiteLogin, step string) error {
	_, err := r.sql.ExecContext(ctx, `UPDATE lite_authorizations SET phase=$3,updated_at=now()
 WHERE id=$1 AND attempts=$2 AND status='checking'`, j.ID, j.Attempt, step)
	return err
}

func (r *accountRepository) CompleteLogin(ctx context.Context, j service.LiteLogin, credentials map[string]any) (int64, error) {
	data, err := json.Marshal(credentials)
	if err != nil {
		return 0, err
	}
	db, err := r.audioDatabase()
	if err != nil {
		return 0, err
	}
	var id int64
	err = db.QueryRowContext(ctx, `SELECT lite_complete_inventory_login($1,$2,$3,$4)`, j.ID, j.Attempt, j.Trace, string(data)).Scan(&id)
	if err == nil {
		r.syncSchedulerAccountSnapshotDetached(ctx, id)
	}
	return id, err
}

func (r *accountRepository) FailLogin(ctx context.Context, j service.LiteLogin, reason string) error {
	_, err := r.sql.ExecContext(ctx, `WITH changed AS (
 UPDATE lite_authorizations SET status=CASE WHEN $3='account_deleted' THEN 'skipped' ELSE 'failed' END,
 reason=$3,phase='login_failed',lease_until=NULL,updated_at=now()
 WHERE id=$1 AND attempts=$2 AND status='checking' AND set_config('lite.trace_id',$4,true) IS NOT NULL RETURNING unit_id)
 UPDATE lite_units SET void_at=now(),reserved_at=NULL WHERE id IN(SELECT unit_id FROM changed) AND $3='account_deleted'`,
		j.ID, j.Attempt, reason, j.Trace)
	return err
}
