package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"time"
)

func (r *personalRepository) Analysis(ctx context.Context, start, end time.Time, aid, merchant, batch int64) (json.RawMessage, error) {
	var data json.RawMessage
	err := r.db.QueryRowContext(ctx, "SELECT lite_analysis($1,$2,$3,$4,$5)", start, end, aid, merchant, batch).Scan(&data)
	return data, err
}
func (r *accountRepository) ClaimRenewal(ctx context.Context) (j service.LiteRenewal, err error) {
	db, err := r.audioDatabase()
	if err != nil {
		return j, err
	}
	err = db.QueryRowContext(ctx, `WITH next AS (
 SELECT id,status FROM lite_authorizations WHERE unit_id IS NULL AND
 (status IN ('renew','verify') OR (status='checking' AND lease_until<now()))
 ORDER BY updated_at LIMIT 1 FOR UPDATE SKIP LOCKED
 )
 UPDATE lite_authorizations a SET status='checking',attempts=attempts+1,updated_at=now(),lease_until=now()+interval '3 minutes'
 FROM next n WHERE n.id=a.id RETURNING a.id,a.account_id,a.attempts,n.status='renew'`).Scan(&j.ID, &j.AccountID, &j.Attempt, &j.Renew)
	if errors.Is(err, sql.ErrNoRows) {
		return j, nil
	}
	return j, err
}
func (r *accountRepository) FinishRenewal(ctx context.Context, j service.LiteRenewal, status, reason string) error {
	_, err := r.sql.ExecContext(ctx, `WITH change AS (
   UPDATE lite_authorizations SET status=$3,reason=$4,updated_at=now(),lease_until=NULL
   WHERE id=$1 AND attempts=$2 AND status='checking' RETURNING account_id)
   INSERT INTO lite_account_events(account_id,kind,source,after_value,detail)
   SELECT account_id,'reauth','system',$3,jsonb_build_object('reason',$4::text) FROM change`, j.ID, j.Attempt, status, reason)
	return err
}
func (r *accountRepository) CaptureWeek(ctx context.Context) error {
	_, err := r.sql.ExecContext(ctx, "SELECT lite_capture_week(),lite_release_inactive_jobs()")
	return err
}
