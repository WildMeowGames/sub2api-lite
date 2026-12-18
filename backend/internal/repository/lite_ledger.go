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

func (r *personalRepository) StartCashier(ctx context.Context, request string, draft json.RawMessage) (int64, bool, error) {
	var id int64
	var acquired bool
	err := r.db.QueryRowContext(ctx, "SELECT oid,acquired FROM lite_start_cashier($1,$2)", request, string(draft)).Scan(&id, &acquired)
	return id, acquired, err
}

func (r *personalRepository) FinishCashier(ctx context.Context, request, trade, sealedURL string, rejected bool) error {
	_, err := r.db.ExecContext(ctx, "SELECT lite_finish_cashier($1,$2,$3,$4)", request, trade, sealedURL, rejected)
	return err
}

func (r *personalRepository) CashierURL(ctx context.Context, order int64) (string, error) {
	var value string
	err := r.db.QueryRowContext(ctx, "SELECT sealed_url FROM lite_pending_cashiers WHERE id=$1", order).Scan(&value)
	return value, err
}

func (r *personalRepository) WaitingCashiers(ctx context.Context, id int64) ([]service.CashierOrder, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT o.id,c.request_id::text,m.platform,o.merchant_order,o.url,o.method,
      coalesce(c.sealed_url,''),o.quantity,c.waiting_until,c.observed FROM lite_cashiers c JOIN lite_orders o ON o.id=c.order_id
      JOIN lite_merchants m ON m.id=o.merchant_id
      WHERE o.paid_at IS NULL AND o.cancelled_at IS NULL AND o.merchant_order IS NOT NULL
      AND (($1::bigint=0 AND c.observed IN ('pending','syncing') AND c.waiting_until>now()) OR (o.id=$1 AND c.observed IN ('pending','manual','received','syncing')))
      AND NOT EXISTS(SELECT FROM lite_receipts WHERE order_id=o.id AND payment_state IN ('closed','refunded','paid'))`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []service.CashierOrder
	for rows.Next() {
		var o service.CashierOrder
		if err = rows.Scan(&o.ID, &o.Trace, &o.Platform, &o.Trade, &o.Link, &o.Method, &o.Sealed, &o.Quantity, &o.Until, &o.Observed); err != nil {
			return nil, err
		}
		result = append(result, o)
	}
	return result, rows.Err()
}

func (r *personalRepository) ObserveCashier(ctx context.Context, id int64, state string, receipt json.RawMessage) error {
	if len(receipt) == 0 {
		receipt = json.RawMessage("null")
	}
	_, err := r.db.ExecContext(ctx, "SELECT lite_observe_cashier($1,$2,$3)", id, state, string(receipt))
	return err
}
func (r *personalRepository) BookCommand(ctx context.Context, request, op string, data json.RawMessage) (int64, error) {
	var id int64
	err := r.db.QueryRowContext(ctx, "SELECT lite_run_command($1,$2,$3,$4)", request, op, string(data), service.LiteActionScope(op)).Scan(&id)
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
