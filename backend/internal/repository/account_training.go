package repository

import (
	"context"
	"database/sql"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

const trainingAccounts = `a.deleted_at IS NULL AND a.platform='openai' AND a.type='oauth'
 AND a.parent_account_id IS NULL AND a.status='active'
 AND nullif(btrim(a.credentials->>'access_token'),'') IS NOT NULL
 AND a.extra->'synthetic_ui_test' IS DISTINCT FROM 'true'::jsonb
 AND NOT EXISTS (SELECT FROM lite_current_access d WHERE d.account_id=a.id)`

func readTrainingSettings(ctx context.Context, db interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}) (s service.TrainingSettings, err error) {
	err = db.QueryRowContext(ctx, `SELECT c.training_enabled,
 count(*) FILTER (WHERE a.extra->>'privacy_mode'=CASE WHEN c.training_enabled THEN 'training_on' ELSE 'training_off' END),
 count(*) FILTER (WHERE a.extra->>'privacy_mode'='training_pending'),
 count(*) FILTER (WHERE a.extra->>'privacy_mode' IN ('training_set_failed','training_set_cf_blocked'))
 FROM account_automation_config c LEFT JOIN accounts a ON `+trainingAccounts+`
 WHERE c.id=1 GROUP BY c.training_enabled`).Scan(&s.Enabled, &s.Confirmed, &s.Pending, &s.Failed)
	return
}

func (r *accountRepository) TrainingSettings(ctx context.Context) (service.TrainingSettings, error) {
	db, err := r.audioDatabase()
	if err != nil {
		return service.TrainingSettings{}, err
	}
	return readTrainingSettings(ctx, db)
}

func (r *accountRepository) SetTrainingSettings(ctx context.Context, enabled bool) (service.TrainingSettings, error) {
	var s service.TrainingSettings
	db, err := r.audioDatabase()
	if err != nil {
		return s, err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return s, err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err = tx.ExecContext(ctx, "UPDATE account_automation_config SET training_enabled=$1 WHERE id=1", enabled); err != nil {
		return s, err
	}
	// Resaving retries unconfirmed accounts without touching confirmed ones.
	if _, err = tx.ExecContext(ctx, `UPDATE accounts a SET updated_at=now(),
 extra=coalesce(a.extra,'{}'::jsonb)||jsonb_build_object('training_allowed',$1::boolean,'privacy_mode','training_pending')
 WHERE `+trainingAccounts+` AND (a.extra->'training_allowed' IS DISTINCT FROM to_jsonb($1::boolean)
 OR coalesce(a.extra->>'privacy_mode','') NOT IN ('training_pending',CASE WHEN $1 THEN 'training_on' ELSE 'training_off' END))`, enabled); err != nil {
		return s, err
	}
	s, err = readTrainingSettings(ctx, tx)
	if err != nil {
		return s, err
	}
	return s, tx.Commit()
}

func (r *accountRepository) PendingTrainingIDs(ctx context.Context) ([]int64, error) {
	db, err := r.audioDatabase()
	if err != nil {
		return nil, err
	}
	rows, err := db.QueryContext(ctx, `SELECT a.id FROM accounts a WHERE `+trainingAccounts+`
 AND a.extra->>'privacy_mode'='training_pending' ORDER BY a.id LIMIT 16`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// A new choice, credential replacement or verification challenge can arrive
// while the provider is processing the request. Never commit a stale result.
func (r *accountRepository) SaveTrainingResult(ctx context.Context, id int64, token string, allowed bool, mode string) (bool, error) {
	result, err := r.sql.ExecContext(ctx, `UPDATE accounts a SET updated_at=now(),
 extra=jsonb_set(a.extra,'{privacy_mode}',to_jsonb($4::text))
 WHERE a.id=$1 AND `+trainingAccounts+` AND a.credentials->>'access_token'=$2
 AND a.extra->'training_allowed'=to_jsonb($3::boolean)
 AND a.extra->>'privacy_mode' IN ('training_pending','training_set_failed','training_set_cf_blocked')`, id, token, allowed, mode)
	if err != nil {
		return false, err
	}
	n, err := result.RowsAffected()
	return n == 1, err
}
