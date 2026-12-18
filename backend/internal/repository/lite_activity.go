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

// Keyset pagination keeps the original microseconds and the signed ID so
// concurrent writes do not shift older pages, even for simultaneous events.
func (r *personalRepository) ListActivity(ctx context.Context, q service.LiteActivityFilter) (json.RawMessage, error) {
	var result json.RawMessage
	err := r.db.QueryRowContext(ctx, `
 SELECT coalesce(jsonb_agg(t ORDER BY occurred_at DESC,id DESC),'[]') FROM (
 SELECT * FROM lite_activity_feed
 WHERE ($1='' OR scope=$1) AND ($2='' OR trace_id=$2)
  AND ($3='' OR outcome=$3 OR ($3='problems' AND outcome IN ('failed','attention','retry')))
  AND ($4::bigint=0 OR account_id=$4) AND ($5::bigint=0 OR order_id=$5) AND ($6::bigint=0 OR job_id=$6)
  AND ($7::timestamptz IS NULL OR occurred_at>=$7) AND ($8::timestamptz IS NULL OR occurred_at<$8)
  AND ($9::timestamptz IS NULL OR (occurred_at,id)<($9,$10::bigint))
 ORDER BY occurred_at DESC,id DESC LIMIT 51
 ) t`, q.Scope, q.Trace, q.Outcome, q.AccountID, q.OrderID, q.JobID, q.From, q.To, q.Before, q.BeforeID).Scan(&result)
	return result, err
}
