package repository

import (
	"cmp"
	"context"
	"encoding/json"
	"slices"
	"time"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	dbaccount "github.com/Wei-Shaw/sub2api/ent/account"
	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
	"github.com/Wei-Shaw/sub2api/internal/service"
)

// Apply the category before counting, sorting and pagination. Bulk actions and
// exports use the same path as the cards.
func (r *accountRepository) accountOverviewQuery(ctx context.Context, platform, kind, status, search string, groupID int64, privacy string, params pagination.PaginationParams) (*dbent.AccountQuery, []int64, error) {
	category := ""
	if service.IsOverviewCategory(status) {
		category, status = status, ""
	}
	q := r.accountListFilteredQuery(platform, kind, status, groupID, privacy)
	if err := filterAccountNames(ctx, q, search); err != nil {
		return nil, nil, err
	}
	var sortOverview bool
	switch params.SortBy {
	case "remaining_5h", "remaining_7d", "reset_5h", "reset_7d", "quota_updated", "audio_checked_at", "disabled_at", "access_confirmed_at", "restriction_reset":
		sortOverview = true
	}
	if category == "" && !sortOverview {
		return q, nil, nil
	}
	items, err := r.overviewRows(ctx, q)
	if err != nil {
		return nil, nil, err
	}
	if category == "paused" || category == service.AudioDegraded || params.SortBy == "audio_checked_at" || params.SortBy == "disabled_at" {
		if _, err := r.addAudioInfo(ctx, items); err != nil {
			return nil, nil, err
		}
	}
	ids := make([]int64, 0, len(items))
	for id, row := range items {
		if row.Matches(category) {
			ids = append(ids, id)
		}
	}
	if sortOverview {
		orderOverviewIDs(ids, items, params.SortBy, params.NormalizedSortOrder(pagination.SortOrderAsc) == pagination.SortOrderDesc)
		return q, ids, nil
	}
	return q.Where(dbaccount.IDIn(ids...)), nil, nil
}

func orderOverviewIDs(ids []int64, items map[int64]service.AccountOverview, key string, descending bool) {
	now := time.Now()
	values := make(map[int64]float64, len(ids))
	for _, id := range ids {
		if value, ok := items[id].SortValue(key, now); ok {
			values[id] = value
		}
	}
	slices.SortFunc(ids, func(a, b int64) int {
		x, xKnown := values[a]
		y, yKnown := values[b]
		switch {
		case xKnown != yKnown:
			if xKnown {
				return -1
			}
			return 1
		case x == y:
			return cmp.Compare(a, b)
		case descending:
			return cmp.Compare(y, x)
		default:
			return cmp.Compare(x, y)
		}
	})
}

// Only fetch full account records for the requested page, preserving the order
// computed from all matching windows before pagination.
func (r *accountRepository) overviewPage(ctx context.Context, q *dbent.AccountQuery, ids []int64, params pagination.PaginationParams) ([]service.Account, *pagination.PaginationResult, error) {
	result := paginationResultFromTotal(int64(len(ids)), params)
	start := params.Offset()
	if start >= len(ids) {
		return []service.Account{}, result, nil
	}
	page := ids[start:min(start+params.Limit(), len(ids))]
	rows, err := q.Where(dbaccount.IDIn(page...)).All(ctx)
	if err != nil {
		return nil, nil, err
	}
	order := make(map[int64]int, len(page))
	for i, id := range page {
		order[id] = i
	}
	slices.SortFunc(rows, func(a, b *dbent.Account) int { return cmp.Compare(order[a.ID], order[b.ID]) })
	accounts, err := r.accountsToService(ctx, rows)
	return accounts, result, err
}

func (r *accountRepository) overviewRows(ctx context.Context, q *dbent.AccountQuery) (map[int64]service.AccountOverview, error) {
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
	if len(data) == 0 {
		return data, nil
	}
	issues, err := r.sql.QueryContext(ctx, `SELECT account_id,category,snapshot
 FROM lite_current_access WHERE account_id IS NOT NULL`)
	if err != nil {
		return nil, err
	}
	defer issues.Close()
	for issues.Next() {
		var id int64
		var category string
		var snapshot []byte
		if err := issues.Scan(&id, &category, &snapshot); err != nil {
			return nil, err
		}
		if _, ok := data[id]; ok {
			entry := service.AccountOverview{Category: category, Schedulable: data[id].Schedulable}
			if category == "verification" {
				entry.Verification = json.RawMessage(snapshot)
			} else {
				entry.Deletion = json.RawMessage(snapshot)
			}
			data[id] = entry
		}
	}
	return data, issues.Err()
}

func (r *accountRepository) AccountOverview(ctx context.Context, kind, search, privacy string) (map[int64]service.AccountOverview, error) {
	q := r.accountListFilteredQuery("", kind, "", 0, privacy)
	if err := filterAccountNames(ctx, q, search); err != nil {
		return nil, err
	}
	data, err := r.overviewRows(ctx, q)
	if err != nil {
		return nil, err
	}
	return r.addAudioInfo(ctx, data)
}

func (r *accountRepository) addAudioInfo(ctx context.Context, data map[int64]service.AccountOverview) (map[int64]service.AccountOverview, error) {
	if len(data) == 0 {
		return data, nil
	}
	rows, err := r.sql.QueryContext(ctx, `SELECT id,audio_check,disabled_at,COALESCE(disable_reason,''),
    coalesce((SELECT nullif(after_value,'ok') FROM lite_account_events WHERE account_id=a.id AND kind='quota_query' ORDER BY id DESC LIMIT 1),'')
    FROM accounts a WHERE deleted_at IS NULL`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var raw []byte
		var at *time.Time
		var reason, quotaError string
		if err = rows.Scan(&id, &raw, &at, &reason, &quotaError); err != nil {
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
		entry.QuotaError = quotaError
		entry.SetDisableInfo(at, reason)
		data[id] = entry
	}
	return data, rows.Err()
}

// First sign-in can require verification or report a ban before an account
// exists. These inventory records have no account IDs or gateway actions.
func (r *accountRepository) AccessInventory(ctx context.Context) (json.RawMessage, error) {
	db, err := r.audioDatabase()
	if err != nil {
		return nil, err
	}
	var result json.RawMessage
	err = db.QueryRowContext(ctx, `SELECT coalesce(jsonb_agg(jsonb_build_object(
	  'id',u.id,'order_id',u.order_id,'job_id',j.job_id,'name',j.proposed_name,'email',u.label,
	  'category',j.category,'snapshot',j.snapshot,'shop',u.shop,'paid_at',u.paid_at,
	  'cost',u.cost,'phone_cost',u.phone_cost,'total_cost',u.total_cost,'currency',u.currency)
	  ORDER BY (j.snapshot->>'confirmed_at')::timestamptz DESC,j.job_id DESC),'[]')
	  FROM lite_current_access j JOIN lite_priced_stock u ON u.id=j.unit_id
	  WHERE j.account_id IS NULL AND u.account_id IS NULL AND u.product='account'
	    AND (u.state='reserved' OR (j.category='deleted' AND u.void_at IS NOT NULL))`).Scan(&result)
	return result, err
}
