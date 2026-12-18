package repository

import (
	"context"
	"crypto/sha256"
	"encoding/json"
)

func (r *personalRepository) AccountReview(ctx context.Context, id, event int64) (json.RawMessage, error) {
	var result json.RawMessage
	err := r.db.QueryRowContext(ctx, "SELECT lite_account_review($1,$2)||jsonb_build_object('sources',lite_sources($1),'deletion',(SELECT snapshot FROM lite_upstream_deletions WHERE account_id=$1))", id, event).Scan(&result)
	return result, err
}

// Repeated failures are observations. Only a recovery needs a success event.
// Guard the result against a concurrent replacement of the account credentials.
func (r *accountRepository) RecordQuotaResult(ctx context.Context, id int64, token, reason string, durationMS int64) error {
	hash := sha256.Sum256([]byte(token))
	_, err := r.sql.ExecContext(ctx, `INSERT INTO lite_account_events(account_id,kind,source,before_value,after_value,detail)
 SELECT id,'quota_query','quota',prior,$3,jsonb_build_object('duration_ms',$4::bigint) FROM (
   SELECT id,(SELECT after_value FROM lite_account_events WHERE kind='quota_query' AND account_id=a.id ORDER BY id DESC LIMIT 1) AS prior
   FROM accounts a WHERE id=$1 AND deleted_at IS NULL AND parent_account_id IS NULL
   AND sha256(convert_to(credentials->>'access_token','UTF8'))=$2
 ) t WHERE $3<>'ok' OR coalesce(prior,'ok')<>'ok'`, id, hash[:], reason, durationMS)
	return err
}
