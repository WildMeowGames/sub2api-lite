package service

import (
	"context"
	"errors"
	"net/http"
	"strings"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/google/uuid"
	"github.com/lib/pq"
)

// Only the explicit inventory_job_id in the creation request selects a
// reservation. Diagnostic headers are never used as permission to consume it.
func (s *adminServiceImpl) createInventoryAccount(ctx context.Context, input *CreateAccountInput) (*Account, error) {
	job := *input.InventoryJobID
	identity, _ := input.Credentials["chatgpt_account_id"].(string)
	access, _ := input.Credentials["access_token"].(string)
	if job <= 0 || input.Platform != PlatformOpenAI || input.Type != AccountTypeOAuth ||
		strings.TrimSpace(identity) == "" || strings.TrimSpace(access) == "" {
		return nil, infraerrors.BadRequest("INVENTORY_IDENTITY_REQUIRED", "请在库存任务中完成本人授权并核对账号身份")
	}
	trace, err := uuid.Parse(input.InventoryTrace)
	if err != nil || trace == uuid.Nil {
		trace = uuid.New()
	}
	tx, err := s.entClient.Tx(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	ctx = dbent.NewTxContext(ctx, tx)
	if _, err = tx.Client().ExecContext(ctx, "SELECT set_config('lite.trace_id',$1,true)", trace.String()); err != nil {
		return nil, err
	}
	// Create, BindGroups and the scheduler outbox all use the transaction in
	// ctx. Privacy updates registered by createAccount run only after commit.
	account, err := s.createAccount(ctx, input)
	if err != nil {
		return nil, err
	}
	// The same locked identity, reservation and expiry checks are used when
	// attaching an existing account. A stale second window rolls back in full.
	_, err = tx.Client().ExecContext(ctx, `SELECT lite_inventory('bind',
		jsonb_build_object('job_id',$1::bigint,'account_id',$2::bigint))`, job, account.ID)
	if err != nil {
		var pg *pq.Error
		if errors.As(err, &pg) && pg.Code == "P0001" {
			return nil, infraerrors.New(http.StatusConflict, "INVENTORY_BIND_CONFLICT", pg.Message+"，本次未创建账号")
		}
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return account, nil
}
