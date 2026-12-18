package service

import (
	"context"
	"encoding/json"
	"time"
)

type BookError string

func (e BookError) Error() string { return string(e) }

type LiteLedger interface {
	Analysis(context.Context, time.Time, time.Time, int64, int64, int64, int64) (json.RawMessage, error)
	Books(context.Context) (json.RawMessage, error)
	BookCommand(context.Context, string, string, json.RawMessage) (int64, error)
	AddVoucher(context.Context, int64, string, []byte) error
	Voucher(context.Context, int64) (string, []byte, error)
}

// Only a committed operation or an inventory job transition can prove a
// local write. A diagnostic, receipt or HTTP status alone never suffices.
type LiteWriteResult struct {
	Committed bool  `json:"committed"`
	ID        int64 `json:"id,omitempty"`
	OrderID   int64 `json:"order_id,omitempty"`
	JobID     int64 `json:"job_id,omitempty"`
	AccountID int64 `json:"account_id,omitempty"`
}

type LiteWriteReader interface {
	LookupLiteWrite(context.Context, string, string, int64) (LiteWriteResult, error)
}

type LiteCashier interface {
	StartCashier(ctx context.Context, request string, draft json.RawMessage) (id int64, acquired bool, err error)
	FinishCashier(ctx context.Context, request, trade, sealedURL string, rejected bool) error
	CashierURL(ctx context.Context, order int64) (string, error)
}

type CashierOrder struct {
	ID                                                     int64
	Trace, Platform, Trade, Link, Method, Sealed, Observed string
	Quantity                                               int
	Until                                                  time.Time
}

type CashierResults interface {
	WaitingCashiers(context.Context, int64) ([]CashierOrder, error)
	ObserveCashier(context.Context, int64, string, json.RawMessage) error
}
