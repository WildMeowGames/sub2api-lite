package service

import (
	"context"
	"errors"
	"testing"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"github.com/DATA-DOG/go-sqlmock"
	dbent "github.com/Wei-Shaw/sub2api/ent"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/google/uuid"
	"github.com/lib/pq"
	"github.com/stretchr/testify/require"
)

type liteCreationRepo struct {
	AccountRepository
	tx       *dbent.Tx
	groupErr error
}

func (r *liteCreationRepo) Create(ctx context.Context, account *Account) error {
	r.tx = dbent.TxFromContext(ctx)
	if r.tx == nil {
		return errors.New("creation outside transaction")
	}
	account.ID = 17
	return nil
}

func (r *liteCreationRepo) BindGroups(ctx context.Context, id int64, ids []int64) error {
	if dbent.TxFromContext(ctx) != r.tx || id != 17 || len(ids) != 1 || ids[0] != 1 {
		return errors.New("wrong account or group transaction")
	}
	return r.groupErr
}

func (r *liteCreationRepo) GetByID(context.Context, int64) (*Account, error) {
	return &Account{ID: 17, Type: AccountTypeOAuth, Platform: PlatformOpenAI}, nil
}

func TestLiteInventoryAccountTransaction(t *testing.T) {
	for _, testcase := range []string{"ok", "stale", "group", "incomplete"} {
		t.Run(testcase, func(t *testing.T) {
			db, mock, err := sqlmock.New()
			require.NoError(t, err)
			client := dbent.NewClient(dbent.Driver(entsql.OpenDB(dialect.Postgres, db)))
			defer client.Close()
			repo := &liteCreationRepo{}
			svc := &adminServiceImpl{accountRepo: repo, entClient: client}
			job := int64(9)
			input := &CreateAccountInput{
				InventoryJobID: &job, InventoryTrace: uuid.NewString(),
				Platform: PlatformOpenAI, Type: AccountTypeOAuth, GroupIDs: []int64{1},
				Credentials: map[string]any{"access_token": "fixture", "chatgpt_account_id": "demo"},
			}
			if testcase == "incomplete" {
				delete(input.Credentials, "chatgpt_account_id")
			} else {
				mock.ExpectBegin()
				mock.ExpectExec("SELECT set_config").WithArgs(input.InventoryTrace).WillReturnResult(sqlmock.NewResult(0, 1))
				if testcase == "group" {
					repo.groupErr = errors.New("group unavailable")
				} else {
					bind := mock.ExpectExec("SELECT lite_inventory").WithArgs(job, int64(17))
					if testcase == "stale" {
						bind.WillReturnError(&pq.Error{Code: "P0001", Message: "任务已处理"})
					} else {
						bind.WillReturnResult(sqlmock.NewResult(0, 1))
					}
				}
				if testcase == "ok" {
					mock.ExpectCommit()
				} else {
					mock.ExpectRollback()
				}
			}
			account, err := svc.CreateAccount(context.Background(), input)
			if testcase == "ok" {
				require.NoError(t, err)
				require.Equal(t, int64(17), account.ID)
			} else {
				require.Error(t, err)
				require.Nil(t, account)
				if testcase == "stale" {
					require.Equal(t, 409, infraerrors.Code(err))
				}
			}
			require.NoError(t, mock.ExpectationsWereMet())
		})
	}
}
