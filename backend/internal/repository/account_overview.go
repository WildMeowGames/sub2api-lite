package repository

import (
	"context"
	"encoding/json"
	"time"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	dbaccount "github.com/Wei-Shaw/sub2api/ent/account"
	"github.com/Wei-Shaw/sub2api/internal/service"
)

// Apply the category before counting, sorting and pagination. Bulk actions and
// exports use the same path as the cards.
func (r *accountRepository) accountOverviewQuery(ctx context.Context, platform, kind, status, search string, groupID int64, privacy string) (*dbent.AccountQuery, error) {
	category := ""
	if service.IsOverviewCategory(status) {
		category, status = status, ""
	}
	q := r.accountListFilteredQuery(platform, kind, status, groupID, privacy)
	if err := filterAccountNames(ctx, q, search); err != nil {
		return nil, err
	}
	if category != "" {
		items, err := overviewRows(ctx, q)
		if err != nil {
			return nil, err
		}
		ids := make([]int64, 0, len(items))
		for id, row := range items {
			if row.Matches(category) {
				ids = append(ids, id)
			}
		}
		q.Where(dbaccount.IDIn(ids...))
	}
	return q, nil
}

func overviewRows(ctx context.Context, q *dbent.AccountQuery) (map[int64]service.AccountOverview, error) {
	rows, err := q.Clone().Select(dbaccount.FieldID, dbaccount.FieldPlatform, dbaccount.FieldType, dbaccount.FieldStatus,
		dbaccount.FieldSchedulable, dbaccount.FieldExpiresAt, dbaccount.FieldRateLimitResetAt, dbaccount.FieldOverloadUntil,
		dbaccount.FieldTempUnschedulableUntil, dbaccount.FieldParentAccountID, dbaccount.FieldExtra, dbaccount.FieldCredentials).All(ctx)
	if err != nil {
		return nil, err
	}
	data := make(map[int64]service.AccountOverview, len(rows))
	now := time.Now()
	for _, row := range rows {
		data[row.ID] = service.AccountOverviewAt(accountEntityToService(row), now)
	}
	return data, nil
}

func (r *accountRepository) AccountOverview(ctx context.Context, kind, search, privacy string) (map[int64]service.AccountOverview, error) {
	q := r.accountListFilteredQuery("", kind, "", 0, privacy)
	if err := filterAccountNames(ctx, q, search); err != nil {
		return nil, err
	}
	data, err := overviewRows(ctx, q)
	if err != nil || len(data) == 0 {
		return data, err
	}
	rows, err := r.sql.QueryContext(ctx, `SELECT id,audio_check,disabled_at,COALESCE(disable_reason,'') FROM accounts
 WHERE deleted_at IS NULL AND (audio_check IS NOT NULL OR NOT schedulable)`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var raw []byte
		var at *time.Time
		var reason string
		if err = rows.Scan(&id, &raw, &at, &reason); err != nil {
			return nil, err
		}
		entry, ok := data[id]
		if !ok {
			continue
		}
		if len(raw) > 0 {
			if err = json.Unmarshal(raw, &entry.Audio); err != nil {
				return nil, err
			}
		}
		entry.DisabledAt = at
		entry.DisableReason = reason
		data[id] = entry
	}
	return data, rows.Err()
}
