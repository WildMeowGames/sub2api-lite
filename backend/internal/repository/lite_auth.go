package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

func (r *personalRepository) Analysis(ctx context.Context, start, end time.Time, aid, merchant, batch, before int64) (json.RawMessage, error) {
	var data json.RawMessage
	err := r.db.QueryRowContext(ctx, "SELECT lite_analysis_page($1,$2,$3,$4,$5,$6)", start, end, aid, merchant, batch, before).Scan(&data)
	return data, err
}
func (r *accountRepository) ClaimRenewal(ctx context.Context) (j service.LiteRenewal, err error) {
	db, err := r.audioDatabase()
	if err != nil {
		return j, err
	}
	err = db.QueryRowContext(ctx, `WITH next AS (
 SELECT id,status,gen_random_uuid()::text AS trace FROM lite_authorizations WHERE unit_id IS NULL
 AND (NOT automatic OR (SELECT auto_relogin_enabled FROM account_automation_config WHERE id=1)) AND
 ((status IN ('renew','verify') AND (retry_at IS NULL OR retry_at<=now())) OR
  (status='checking' AND phase NOT LIKE 'login_%' AND lease_until<now()))
 ORDER BY updated_at,id LIMIT 1 FOR UPDATE SKIP LOCKED
 )
 UPDATE lite_authorizations a SET status='checking',phase='renew_start',attempts=attempts+1,updated_at=now(),retry_at=NULL,lease_until=now()+interval '3 minutes'
 FROM next n WHERE n.id=a.id AND set_config('lite.trace_id',n.trace,true) IS NOT NULL
 RETURNING a.id,a.account_id,a.attempts,a.retry_count,n.status='renew',n.status='checking',n.trace,
 coalesce((SELECT encode(sha256(convert_to(coalesce(credentials->>'access_token',''),'UTF8')),'hex') FROM accounts WHERE id=a.account_id),'')`).Scan(&j.ID, &j.AccountID, &j.Attempt, &j.Retries, &j.Renew, &j.Recovered, &j.Trace, &j.Version)
	if errors.Is(err, sql.ErrNoRows) {
		return j, nil
	}
	return j, err
}
func (r *accountRepository) FinishRenewal(ctx context.Context, j service.LiteRenewal, status, reason string) error {
	if status == "login" {
		_, err := r.sql.ExecContext(ctx, "SELECT lite_schedule_relogin($1,$2,$3,$4)", j.ID, j.Attempt, j.Version, j.Trace)
		return err
	}
	if reason == "account_deleted" || reason == "account_deactivated" {
		_, err := r.sql.ExecContext(ctx, `SELECT lite_confirm_upstream_deletion($1,$2,$3,$4,$5)`, j.ID, j.Attempt, j.Version, j.Trace, reason)
		return err
	}
	status, delay := j.NextAttempt(status, reason)
	result, err := r.sql.ExecContext(ctx, `WITH change AS (
   UPDATE lite_authorizations SET status=$3,reason=$4,updated_at=now(),lease_until=NULL,
   retry_at=CASE WHEN $6::int>0 THEN now()+make_interval(secs=>$6::int) END,
   retry_count=CASE WHEN $6::int>0 THEN retry_count+1 ELSE 0 END
   WHERE id=$1 AND attempts=$2 AND status='checking' AND set_config('lite.trace_id',$5,true) IS NOT NULL RETURNING account_id)
   INSERT INTO lite_account_events(account_id,kind,source,after_value,detail)
   SELECT account_id,'reauth','system',$3,jsonb_build_object('reason',$4::text,'job_id',$1::bigint) FROM change`, j.ID, j.Attempt, status, reason, j.Trace, delay)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err == nil && n == 0 {
		service.RecordLiteActivity(r, service.LiteActivity{Trace: j.Trace, Scope: "authorization", Step: "save_job",
			AccountID: j.AccountID, JobID: j.ID, Outcome: "attention", Reason: "stale_attempt", Info: service.LiteActivityInfo{Attempt: j.Attempt}})
	}
	return err
}
func (r *accountRepository) CaptureWeek(ctx context.Context) error {
	_, err := r.sql.ExecContext(ctx, "SELECT lite_capture_week(),lite_release_inactive_jobs()")
	return err
}

func (r *accountRepository) ConfirmLoginDeletion(ctx context.Context, d service.OAuthDeletion, trace string) (bool, error) {
	db, err := r.audioDatabase()
	if err != nil {
		return false, err
	}
	var saved bool
	err = db.QueryRowContext(ctx, `SELECT lite_confirm_login_deletion($1,$2,$3,$4)`, d.Email, d.AccountID, d.Started, trace).Scan(&saved)
	return saved, err
}
