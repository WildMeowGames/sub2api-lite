package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/lib/pq"
)

func (r *accountRepository) ClaimLogin(ctx context.Context) (j service.LiteLogin, err error) {
	db, err := r.audioDatabase()
	if err != nil {
		return j, err
	}
	err = db.QueryRowContext(ctx, "SELECT * FROM lite_claim_login()").
		Scan(&j.ID, &j.UnitID, &j.OrderID, &j.AccountID, &j.Attempt, &j.Retries, &j.Trace, &j.Email, &j.Name, &j.Sealed, &j.Version)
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
	if j.AccountID > 0 {
		err = db.QueryRowContext(ctx, "SELECT lite_complete_relogin($1,$2,$3,$4,$5,$6)", j.ID, j.Attempt, j.Trace, string(data), j.Version, j.UnitID).Scan(&id)
		if err == nil && id == 0 {
			return 0, service.ErrLiteLoginChanged
		}
	} else {
		err = db.QueryRowContext(ctx, `SELECT lite_complete_inventory_login($1,$2,$3,$4)`, j.ID, j.Attempt, j.Trace, string(data)).Scan(&id)
	}
	var pg *pq.Error
	if errors.As(err, &pg) && pg.Code == "P0001" && (pg.Message == "登录身份与原账号不一致" || pg.Message == "登录身份与库存不一致") {
		return 0, service.ErrLiteIdentity
	}
	if err == nil {
		r.syncSchedulerAccountSnapshotDetached(ctx, id)
	}
	return id, err
}

func (r *accountRepository) FailLogin(ctx context.Context, j service.LiteLogin, reason string) error {
	db, err := r.audioDatabase()
	if err != nil {
		return err
	}
	var saved bool
	err = db.QueryRowContext(ctx, "SELECT lite_fail_login($1,$2,$3,$4,$5,$6)", j.ID, j.Attempt, reason, j.Trace, j.Version, j.RetryDelay(reason)).Scan(&saved)
	if err == nil && !saved {
		return service.ErrLiteLoginChanged
	}
	if err == nil && j.AccountID > 0 {
		r.syncSchedulerAccountSnapshotDetached(ctx, j.AccountID)
	}
	return err
}
