package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/lib/pq"
)

func (r *personalRepository) LookupLiteWrite(ctx context.Context, request, action string, job int64) (service.LiteWriteResult, error) {
	var result service.LiteWriteResult
	var err error
	if action == "create_account" {
		// job_state is written by a database trigger in the account transaction.
		// A lost response, later rebind or removal must not undo this evidence.
		err = r.db.QueryRowContext(ctx, `SELECT account_id,order_id,job_id FROM lite_activity
			WHERE trace_id=$1 AND job_id=$2 AND step='job_state' AND scope='authorization'
			AND outcome='ok' AND info->>'after'='done' AND info->>'unit_id' IS NOT NULL
			AND account_id IS NOT NULL AND order_id IS NOT NULL LIMIT 1`, request, job).
			Scan(&result.AccountID, &result.OrderID, &result.JobID)
		result.ID = result.AccountID
	} else {
		err = r.db.QueryRowContext(ctx, `SELECT w.result,coalesce(a.order_id,0),coalesce(a.job_id,0),coalesce(a.account_id,0)
			FROM lite_operations w LEFT JOIN lite_activity a
			ON a.trace_id=w.request_id::text AND a.step=w.action AND a.outcome='ok'
			WHERE w.request_id=$1::uuid AND w.action=$2 AND w.result IS NOT NULL LIMIT 1`, request, action).
			Scan(&result.ID, &result.OrderID, &result.JobID, &result.AccountID)
	}
	if errors.Is(err, sql.ErrNoRows) {
		return service.LiteWriteResult{}, nil
	}
	result.Committed = err == nil
	return result, err
}

func (r *personalRepository) Books(ctx context.Context) (json.RawMessage, error) {
	var result json.RawMessage
	err := r.db.QueryRowContext(ctx, "SELECT lite_book_details()").Scan(&result)
	return result, err
}
func (r *personalRepository) DeliveryByUnit(ctx context.Context, id int64) (string, error) {
	var sealed string
	err := r.db.QueryRowContext(ctx, "SELECT d.sealed FROM lite_delivery_items d JOIN lite_stock s ON s.id=d.unit_id WHERE d.unit_id=$1", id).Scan(&sealed)
	return sealed, err
}

func (r *personalRepository) BookCommand(ctx context.Context, request, op string, data json.RawMessage) (int64, error) {
	var id int64
	var err error
	switch op {
	case "record_purchase":
		err = r.db.QueryRowContext(ctx, "SELECT lite_record_purchase($1,$2)", request, string(data)).Scan(&id)
	case "delete_purchase", "restore_purchase", "purge_purchase":
		err = r.db.QueryRowContext(ctx, "SELECT lite_change_purchase($1,$2,$3)", request, op, string(data)).Scan(&id)
	default:
		err = r.db.QueryRowContext(ctx, "SELECT lite_run_command($1,$2,$3,$4)", request, op, string(data), service.LiteActionScope(op)).Scan(&id)
	}
	var pg *pq.Error
	if errors.As(err, &pg) {
		switch pg.Code {
		case "P0001":
			return 0, service.BookError(pg.Message)
		case "23505":
			if pg.Constraint == "lite_delivery_items_fingerprint_key" {
				return 0, service.BookError("交付内容已登记，请检查库存和「已删除」。已删除的采购可恢复，也可彻底删除后重新登记")
			}
			return 0, service.BookError("商家订单、交易号或库存已登记，未重复处理")
		case "23502", "23514", "23503", "P0002", "22007", "22P02", "22003":
			return 0, service.BookError("请核对必填项、数量、金额和日期")
		}
	}
	return id, err
}
func (r *personalRepository) AddVoucher(ctx context.Context, id int64, mime string, raw []byte) error {
	_, err := r.db.ExecContext(ctx, "INSERT INTO lite_vouchers(cash_id,mime,content) VALUES((SELECT c.id FROM lite_cash c JOIN lite_orders o ON o.id=c.order_id WHERE c.id=$1 FOR UPDATE OF o),$2,$3) ON CONFLICT DO NOTHING", id, mime, raw)
	return err
}
func (r *personalRepository) Voucher(ctx context.Context, id int64) (string, []byte, error) {
	var mime string
	var raw []byte
	err := r.db.QueryRowContext(ctx, "SELECT v.mime,v.content FROM lite_vouchers v JOIN lite_cash c ON c.id=v.cash_id JOIN lite_orders o ON o.id=c.order_id WHERE v.id=$1", id).Scan(&mime, &raw)
	return mime, raw, err
}
