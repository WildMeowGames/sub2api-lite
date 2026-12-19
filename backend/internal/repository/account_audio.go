package repository

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

var _ service.AccountAudioRepository = (*accountRepository)(nil)

func (r *accountRepository) audioDatabase() (*sql.DB, error) {
	db, ok := r.sql.(*sql.DB)
	if !ok || db == nil {
		return nil, errors.New("audio checks require PostgreSQL")
	}
	return db, nil
}

func (r *accountRepository) AudioSettings(ctx context.Context) (s service.AudioSettings, err error) {
	db, err := r.audioDatabase()
	if err != nil {
		return s, err
	}
	err = db.QueryRowContext(ctx, `SELECT enabled,interval_minutes,last_scan_at FROM account_audio_config WHERE id=1`).Scan(&s.Enabled, &s.IntervalMinutes, &s.LastScanAt)
	return
}

func (r *accountRepository) SetAudioSettings(ctx context.Context, enabled bool, minutes int) (s service.AudioSettings, err error) {
	db, err := r.audioDatabase()
	if err != nil {
		return s, err
	}
	err = db.QueryRowContext(ctx, `
 UPDATE account_audio_config
 SET enabled=$1,interval_minutes=$2,
 revision=revision+CASE WHEN enabled<>$1 OR interval_minutes<>$2 THEN 1 ELSE 0 END,
 enabled_at=CASE WHEN NOT enabled AND $1 THEN now() ELSE enabled_at END,
 last_scan_at=CASE WHEN enabled<>$1 THEN NULL ELSE last_scan_at END
 WHERE id=1 RETURNING enabled,interval_minutes,last_scan_at`, enabled, minutes).Scan(&s.Enabled, &s.IntervalMinutes, &s.LastScanAt)
	return
}

// A single database claim covers all workers. Only completed business calls
// (usage_logs) and live account concurrency count as activity.
func (r *accountRepository) ClaimAudioScan(ctx context.Context) (scan service.AudioScan, err error) {
	rows, err := r.sql.QueryContext(ctx, `WITH tick AS (
  UPDATE account_audio_config SET last_scan_at=date_trunc('minute',now())
  WHERE id=1 AND enabled AND date_trunc('minute',now()) >=
    COALESCE(last_scan_at,date_trunc('minute',enabled_at)) + make_interval(mins=>interval_minutes)
  RETURNING last_scan_at,revision,enabled_at,interval_minutes
 )
 SELECT t.last_scan_at,t.revision,t.interval_minutes,a.id,u.account_id IS NOT NULL
 FROM tick t JOIN accounts a ON a.deleted_at IS NULL AND a.platform='openai' AND a.type IN ('oauth','setup-token')
 LEFT JOIN LATERAL (
  SELECT DISTINCT account_id FROM usage_logs
  WHERE created_at>=GREATEST(t.enabled_at,t.last_scan_at-make_interval(mins=>t.interval_minutes))
   AND created_at<t.last_scan_at AND api_key_id>0
 ) u ON u.account_id=a.id
 WHERE a.status='active' AND a.schedulable AND a.parent_account_id IS NULL
 AND NOT EXISTS (SELECT FROM lite_current_access c WHERE c.account_id=a.id)
 AND (a.expires_at IS NULL OR a.expires_at>now())
 AND (a.rate_limit_reset_at IS NULL OR a.rate_limit_reset_at<=now())
 AND (a.overload_until IS NULL OR a.overload_until<=now())
 AND (a.temp_unschedulable_until IS NULL OR a.temp_unschedulable_until<=now())
 ORDER BY a.id`)
	if err != nil {
		return scan, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var recent bool
		if err = rows.Scan(&scan.At, &scan.Revision, &scan.IntervalMinutes, &id, &recent); err != nil {
			return scan, err
		}
		if recent {
			scan.IDs = append(scan.IDs, id)
		} else {
			scan.Candidates = append(scan.Candidates, id)
		}
	}
	return scan, rows.Err()
}

func (r *accountRepository) AudioScanCurrent(ctx context.Context, scan service.AudioScan) (bool, error) {
	db, err := r.audioDatabase()
	if err != nil {
		return false, err
	}
	var current bool
	err = db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM account_audio_config
 WHERE id=1 AND enabled AND revision=$1 AND last_scan_at=$2)`, scan.Revision, scan.At).Scan(&current)
	return current, err
}

// Commit the verdict and scheduling change together. A settings change cancels
// outstanding automatic decisions, including probes already in flight.
func (r *accountRepository) SaveAudioResult(ctx context.Context, a *service.Account, result service.AudioResult, scan *service.AudioScan, token string) (bool, error) {
	db, err := r.audioDatabase()
	if err != nil {
		return false, err
	}
	raw, err := json.Marshal(result)
	if err != nil {
		return false, err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	if scan != nil {
		var revision int64
		err = tx.QueryRowContext(ctx, `SELECT revision FROM account_audio_config WHERE id=1 AND enabled AND revision=$1 AND last_scan_at=$2 FOR SHARE`, scan.Revision, scan.At).Scan(&revision)
		if errors.Is(err, sql.ErrNoRows) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
	}
	// Discard late probe results after a credential change.
	if token == "" {
		token = a.GetOpenAIAccessToken()
	}
	fingerprint := sha256.Sum256([]byte(token))
	// Manual checks (including batches) and automatic scans share the same pause policy.
	pause := result.Verdict == service.AudioDegraded && result.Reason == "audio_unsupported"
	if pause {
		// Read at commit time so disabling the setting also covers in-flight checks.
		if err := tx.QueryRowContext(ctx, `SELECT pause_on_degraded FROM account_automation_config WHERE id=1 FOR SHARE`).Scan(&pause); err != nil {
			return false, err
		}
	}
	res, err := tx.ExecContext(ctx, `UPDATE accounts SET audio_check=$2::jsonb,
 schedulable=CASE WHEN $3 THEN false ELSE schedulable END,
 updated_at=CASE WHEN $3 THEN now() ELSE updated_at END
 FROM (SELECT set_config('lite.check_ms',$8::bigint::text,true)) AS timing
 WHERE id=$1 AND deleted_at IS NULL AND platform='openai'
 AND NOT EXISTS (SELECT FROM lite_current_access c WHERE c.account_id=accounts.id)
 AND COALESCE(credentials->>'chatgpt_account_id','')=$4
 AND (NOT $5 OR (status='active' AND schedulable))
 AND sha256(convert_to(COALESCE(credentials->>'access_token',''),'UTF8'))=$7
 AND (audio_check IS NULL OR (audio_check->>'checked_at')::timestamptz < $6)`,
		a.ID, string(raw), pause, a.GetCredential("chatgpt_account_id"), scan != nil, result.CheckedAt, fingerprint[:], result.DurationMS)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	if err != nil || n == 0 {
		return false, err
	}
	authChanged := false
	if result.Verdict == service.AudioHealthy || result.Verdict == service.AudioDegraded || result.HTTPStatus == http.StatusUnauthorized {
		authChanged, err = recordOpenAIAuth(ctx, tx, a.ID, token, result.HTTPStatus == http.StatusUnauthorized)
		if err != nil {
			return false, err
		}
	}
	if pause {
		if err := enqueueSchedulerOutbox(ctx, tx, service.SchedulerOutboxEventAccountChanged, &a.ID, nil, nil); err != nil {
			return false, err
		}
	}
	if err = tx.Commit(); err != nil {
		return false, err
	}
	if pause || authChanged {
		r.syncSchedulerAccountSnapshotDetached(ctx, a.ID)
	}
	return true, nil
}
