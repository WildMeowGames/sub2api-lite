package repository

import (
	"context"
	"database/sql"
	"errors"
	"time"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/service"
)

type personalRepository struct {
	db       *sql.DB
	accounts *accountRepository
}

func NewPersonalRepository(client *dbent.Client, db *sql.DB, cache service.SchedulerCache) service.PersonalRepository {
	return &personalRepository{db: db, accounts: newAccountRepositoryWithSQL(client, db, cache)}
}

func (r *personalRepository) Key(ctx context.Context, ownerID int64) (string, error) {
	var key string
	err := r.db.QueryRowContext(ctx, `SELECT key FROM api_keys WHERE user_id=$1 AND deleted_at IS NULL`, ownerID).Scan(&key)
	return key, err
}

// Compare and swap so overlapping resets cannot invalidate each other's result.
func (r *personalRepository) ReplaceKey(ctx context.Context, ownerID int64, old, next string) (bool, error) {
	res, err := r.db.ExecContext(ctx, `UPDATE api_keys SET key=$1, updated_at=now()
		WHERE user_id=$2 AND key=$3 AND deleted_at IS NULL`, next, ownerID, old)
	if err != nil {
		return false, err
	}
	count, err := res.RowsAffected()
	return count == 1, err
}

func (r *personalRepository) Proxy(ctx context.Context) (string, int, error) {
	var host string
	var port int
	err := r.db.QueryRowContext(ctx, `SELECT host, port FROM proxies WHERE status='active' AND deleted_at IS NULL`).Scan(&host, &port)
	if errors.Is(err, sql.ErrNoRows) {
		return "", 0, nil
	}
	return host, port, err
}

func (r *personalRepository) SaveProxy(ctx context.Context, host string, port int) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// Serialize against account imports so every account uses the same endpoint.
	if _, err = tx.ExecContext(ctx, "LOCK TABLE accounts IN SHARE ROW EXCLUSIVE MODE"); err != nil {
		return err
	}
	if host == "" {
		_, err = tx.ExecContext(ctx, "UPDATE proxies SET deleted_at=now(), updated_at=now() WHERE deleted_at IS NULL")
	} else {
		_, err = tx.ExecContext(ctx, `INSERT INTO proxies (name, protocol, host, port, status, created_at, updated_at)
			VALUES ('HTTP', 'http', $1, $2, 'active', now(), now())
			ON CONFLICT ((1)) WHERE deleted_at IS NULL DO UPDATE SET
			host=$1, port=$2, protocol='http', status='active', expires_at=NULL, updated_at=now()`, host, port)
	}
	if err != nil {
		return err
	}

	// The trigger also used for account creation resolves the active proxy ID.
	rows, err := tx.QueryContext(ctx, `UPDATE accounts SET proxy_id=NULL, updated_at=now()
		WHERE deleted_at IS NULL RETURNING id`)
	if err != nil {
		return err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err = rows.Scan(&id); err != nil {
			return err
		}
		ids = append(ids, id)
	}
	if err = rows.Err(); err != nil {
		return err
	}
	if len(ids) > 0 {
		if err = enqueueSchedulerOutbox(ctx, tx, service.SchedulerOutboxEventAccountBulkChanged, nil, nil, map[string]any{"account_ids": ids}); err != nil {
			return err
		}
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	syncCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	r.accounts.syncSchedulerAccountSnapshots(syncCtx, ids)
	return nil
}
