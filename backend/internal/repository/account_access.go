package repository

import (
	"context"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/lib/pq"
)

// Read only the current classification. Historical failures must not block a
// subsequent successful manual authorization.
func (r *accountRepository) AccountAccessIssues(ctx context.Context, ids []int64) (map[int64]service.AccountAccessIssue, error) {
	rows, err := r.sql.QueryContext(ctx, `SELECT account_id,category,coalesce(job_id,0)
 FROM lite_current_access WHERE account_id=ANY($1)`, pq.Array(ids))
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	issues := make(map[int64]service.AccountAccessIssue)
	for rows.Next() {
		var id int64
		var issue service.AccountAccessIssue
		if err = rows.Scan(&id, &issue.Category, &issue.JobID); err != nil {
			return nil, err
		}
		issues[id] = issue
	}
	return issues, rows.Err()
}
