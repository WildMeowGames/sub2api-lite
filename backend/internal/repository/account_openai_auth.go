package repository

import (
	"context"
	"crypto/sha256"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

// Change availability without touching a user's pause, its timestamp or reason.
// Match the token actually sent, so a delayed response cannot mark a new login.
func recordOpenAIAuth(ctx context.Context, db sqlExecutor, id int64, token string, unauthorized bool) (bool, error) {
	if token == "" {
		return false, nil
	}
	fingerprint := sha256.Sum256([]byte(token))
	result, err := db.ExecContext(ctx, `WITH target AS (
 SELECT id, (($3 AND status='active') OR (NOT $3 AND status='error' AND error_message=$4)) AS changed
 FROM accounts WHERE id=$1 AND deleted_at IS NULL AND platform='openai' AND parent_account_id IS NULL
 AND NOT EXISTS (SELECT FROM lite_current_access c WHERE c.account_id=accounts.id)
 AND sha256(convert_to(credentials->>'access_token','UTF8'))=$2 FOR UPDATE
), observed AS (
 UPDATE accounts a SET auth_checked_at=clock_timestamp(), quota_retry_at=NULL,
 status=CASE WHEN NOT COALESCE(t.changed,false) THEN a.status WHEN $3 THEN 'error' ELSE 'active' END,
 error_message=CASE WHEN NOT COALESCE(t.changed,false) THEN a.error_message WHEN $3 THEN $4 ELSE '' END,
 updated_at=CASE WHEN t.changed THEN now() ELSE a.updated_at END
 FROM target t WHERE a.id=t.id RETURNING a.id,t.changed
)
INSERT INTO scheduler_outbox(event_type,account_id) SELECT $5,id FROM observed WHERE changed`,
		id, fingerprint[:], unauthorized, service.OpenAIAuthFailureMessage, service.SchedulerOutboxEventAccountChanged)
	if err != nil {
		return false, err
	}
	n, err := result.RowsAffected()
	return n > 0, err
}

func (r *accountRepository) RecordOpenAIQuotaAuth(ctx context.Context, id int64, token string, unauthorized bool) error {
	changed, err := recordOpenAIAuth(ctx, r.sql, id, token, unauthorized)
	if changed {
		r.syncSchedulerAccountSnapshotDetached(ctx, id)
	}
	return err
}
