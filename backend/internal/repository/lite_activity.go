package repository

import (
	"context"
	"encoding/json"
	"github.com/Wei-Shaw/sub2api/internal/service"
)

const writeActivity = `INSERT INTO lite_activity(trace_id,scope,step,outcome,reason,account_id,order_id,job_id,info)
 VALUES($1,$2,$3,$4,$5,nullif($6::bigint,0),nullif($7::bigint,0),nullif($8::bigint,0),$9::jsonb)`

func activityArgs(a service.LiteActivity) []any {
	fields, _ := json.Marshal(a.Info)
	return []any{a.Trace, a.Scope, a.Step, a.Outcome, a.Reason, a.AccountID, a.OrderID, a.JobID, string(fields)}
}
func (r *personalRepository) AddActivity(ctx context.Context, a service.LiteActivity) error {
	_, err := r.db.ExecContext(ctx, writeActivity, activityArgs(a)...)
	return err
}
func (r *accountRepository) AddActivity(ctx context.Context, a service.LiteActivity) error {
	_, err := r.sql.ExecContext(ctx, writeActivity, activityArgs(a)...)
	return err
}

// The same event can be delivered by an older tab and again after a reload.
// This insert never invokes a purchase or authorization command.
func (r *personalRepository) AddClientActivity(ctx context.Context, event string, a service.LiteActivity) error {
	_, err := r.db.ExecContext(ctx, `INSERT INTO lite_activity(trace_id,scope,step,outcome,reason,account_id,order_id,job_id,info,browser_event)
          VALUES($1,$2,$3,$4,$5,nullif($6::bigint,0),nullif($7::bigint,0),nullif($8::bigint,0),$9::jsonb,$10::uuid)
          ON CONFLICT(browser_event) DO NOTHING`, append(activityArgs(a), event)...)
	return err
}

// Keyset pagination keeps the original microseconds and the signed ID so
// concurrent writes do not shift older pages, even for simultaneous events.
func (r *personalRepository) ListActivity(ctx context.Context, q service.LiteActivityFilter) (json.RawMessage, error) {
	var result json.RawMessage
	err := r.db.QueryRowContext(ctx, `
 SELECT coalesce(jsonb_agg(to_jsonb(t) || jsonb_build_object('local',jsonb_strip_nulls(jsonb_build_object(
    'account_name',coalesce(nullif(ac.name,''),removed.name),
    'email',coalesce(nullif(ac.credentials->>'email',''),nullif(ac.extra->>'email_address',''),nullif(ac.extra->>'email',''),removed.email),
    'shop',o.shop,'merchant_order',o.merchant_order,'transaction_no',cash.transaction_no,
    'service_ref',pr.service_ref,'unit_label',nullif(u.label,''))))
    ORDER BY t.occurred_at DESC,t.id DESC),'[]') FROM (
 SELECT * FROM lite_activity_feed
 WHERE ($1='' OR scope=$1) AND ($2='' OR trace_id=$2)
  AND ($3='' OR outcome=$3 OR ($3='problems' AND outcome IN ('failed','attention','retry')))
  AND ($4::bigint=0 OR account_id=$4) AND ($5::bigint=0 OR order_id=$5) AND ($6::bigint=0 OR job_id=$6)
  AND ($7::timestamptz IS NULL OR occurred_at>=$7) AND ($8::timestamptz IS NULL OR occurred_at<$8)
  AND ($9::timestamptz IS NULL OR (occurred_at,id)<($9,$10::bigint))
 ORDER BY occurred_at DESC,id DESC LIMIT 51
 ) t
 LEFT JOIN lite_authorizations j ON j.id=t.job_id
 LEFT JOIN accounts ac ON ac.id=coalesce(t.account_id,j.account_id)
 LEFT JOIN lite_removed removed ON removed.account_id=coalesce(t.account_id,j.account_id)
 LEFT JOIN lite_phone_reviews pr ON pr.id=(t.info->>'review_id')::bigint
 LEFT JOIN lite_entitlements h ON h.id=(t.info->>'hold_id')::bigint
 LEFT JOIN lite_units u ON u.id=coalesce((t.info->>'unit_id')::bigint,h.unit_id,j.unit_id)
 LEFT JOIN lite_orders o ON o.id=coalesce(t.order_id,u.order_id)
 LEFT JOIN lite_cash cash ON cash.order_id=o.id AND
    (CASE WHEN t.info->>'cash_id' IS NOT NULL THEN cash.id=(t.info->>'cash_id')::bigint ELSE cash.refund_of IS NULL END)`, q.Scope, q.Trace, q.Outcome, q.AccountID, q.OrderID, q.JobID, q.From, q.To, q.Before, q.BeforeID).Scan(&result)
	return result, err
}
