package repository

import (
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestLiteAccountOverviewOrder(t *testing.T) {
	now := time.Now()
	row := func(used int, offset time.Duration) service.AccountOverview {
		at := now.Add(offset)
		r := service.AccountOverviewAt(&service.Account{Platform: service.PlatformOpenAI, Type: service.AccountTypeOAuth,
			Extra: map[string]any{"codex_5h_used_percent": used, "codex_5h_reset_at": at.Format(time.RFC3339),
				"codex_7d_used_percent": 100 - used, "codex_7d_reset_at": at.Format(time.RFC3339),
				"codex_usage_updated_at": at.Format(time.RFC3339)}}, now)
		r.Audio = &service.AudioResult{CheckedAt: at}
		r.DisabledAt = &at
		return r
	}
	items := map[int64]service.AccountOverview{1: {}, 2: row(80, time.Hour), 3: row(10, 2*time.Hour), 4: row(100, -time.Hour)}
	check := func(key string, descending bool, want []int64) {
		ids := []int64{4, 1, 3, 2}
		orderOverviewIDs(ids, items, key, descending)
		require.Equal(t, want, ids, key)
	}
	check("remaining_5h", true, []int64{4, 3, 2, 1})
	check("remaining_7d", false, []int64{3, 2, 4, 1})
	check("reset_5h", false, []int64{2, 3, 1, 4})
	check("reset_7d", true, []int64{3, 2, 1, 4})
	for _, key := range []string{"disabled_at", "audio_checked_at", "quota_updated"} {
		check(key, true, []int64{3, 2, 4, 1})
	}
}

func TestLiteAccessAndRestrictionOrder(t *testing.T) {
	now := time.Now()
	early, late := now.Add(time.Hour), now.Add(2*time.Hour)
	items := map[int64]service.AccountOverview{
		1: {},
		2: {Verification: []byte(`{"confirmed_at":"2026-12-19T01:00:00Z"}`)},
		3: {Deletion: []byte(`{"confirmed_at":"2026-12-19T10:00:00+08:00"}`)},
		4: service.AccountOverviewAt(&service.Account{OverloadUntil: &late, RateLimitResetAt: &early}, now),
		5: service.AccountOverviewAt(&service.Account{TempUnschedulableUntil: &early}, now),
	}
	ids := []int64{1, 4, 2, 5, 3}
	orderOverviewIDs(ids, items, "access_confirmed_at", true)
	require.Equal(t, []int64{3, 2, 1, 4, 5}, ids)
	orderOverviewIDs(ids, items, "restriction_reset", false)
	require.Equal(t, []int64{5, 4, 1, 2, 3}, ids)
}
