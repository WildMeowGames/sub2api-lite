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
