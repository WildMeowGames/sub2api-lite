package repository

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/lib/pq"
)

func (r *personalRepository) Books(ctx context.Context) (json.RawMessage, error) {
	var result json.RawMessage
	err := r.db.QueryRowContext(ctx, `SELECT lite_books()||jsonb_build_object('week',coalesce((SELECT jsonb_object_agg(unit_id,verdict) FROM lite_week_snapshots),'{}'))`).Scan(&result)
	return result, err
}
func (r *personalRepository) BookCommand(ctx context.Context, request, op string, data json.RawMessage) (int64, error) {
	var id int64
	err := r.db.QueryRowContext(ctx, "SELECT lite_command($1,$2,$3)", request, op, string(data)).Scan(&id)
	var pg *pq.Error
	if errors.As(err, &pg) {
		switch pg.Code {
		case "P0001":
			return 0, service.BookError(pg.Message)
		case "23505":
			return 0, service.BookError("商家订单、交易号或库存已登记，未重复处理")
		case "23502", "23514", "23503", "P0002", "22007", "22P02", "22003":
			return 0, service.BookError("请核对必填项、数量、金额和日期")
		}
	}
	return id, err
}
func (r *personalRepository) AddVoucher(ctx context.Context, id int64, mime string, raw []byte) error {
	_, err := r.db.ExecContext(ctx, "INSERT INTO lite_vouchers(cash_id,mime,content) VALUES($1,$2,$3) ON CONFLICT DO NOTHING", id, mime, raw)
	return err
}
func (r *personalRepository) Voucher(ctx context.Context, id int64) (string, []byte, error) {
	var mime string
	var raw []byte
	err := r.db.QueryRowContext(ctx, "SELECT mime,content FROM lite_vouchers WHERE id=$1", id).Scan(&mime, &raw)
	return mime, raw, err
}
