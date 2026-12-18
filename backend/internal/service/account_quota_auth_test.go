package service

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type quotaAuthRepo struct {
	*stubQuotaAccountRepo
	auth []bool
}

func (r *quotaAuthRepo) RecordOpenAIQuotaAuth(_ context.Context, id int64, token string, unauthorized bool) error {
	if id == 100 && token == "fake-token" {
		r.auth = append(r.auth, unauthorized)
	}
	return nil
}

func (r *quotaAuthRepo) GetByIDs(_ context.Context, ids []int64) ([]*Account, error) {
	var out []*Account
	for _, id := range ids {
		if a := r.accounts[id]; a != nil {
			out = append(out, a)
		}
	}
	return out, nil
}

func TestLiteQuotaAuth(t *testing.T) {
	ctx := context.Background()
	stamp := time.Now().Add(-time.Hour).UTC().Truncate(time.Second)
	account := &Account{ID: 100, Platform: PlatformOpenAI, Type: AccountTypeOAuth, Status: StatusActive,
		Credentials: map[string]any{"chatgpt_account_id": "example", "access_token": "fake-token"},
		Extra:       map[string]any{"codex_usage_updated_at": stamp.Format(time.RFC3339), "codex_5h_used_percent": 17.0, "codex_7d_used_percent": 38.0}}
	repo := &quotaAuthRepo{stubQuotaAccountRepo: &stubQuotaAccountRepo{accounts: map[int64]*Account{100: account}}}
	cache := &stubQuotaTokenCache{tokens: map[string]string{OpenAITokenCacheKey(account): "fake-token"}}
	var response, reads, details atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path != "/backend-api/wham/usage" {
			details.Add(1)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		reads.Add(1)
		w.WriteHeader(int(response.Load()))
		_, _ = w.Write([]byte(`{"rate_limit":{"primary_window":{"used_percent":26,"limit_window_seconds":18000,"reset_after_seconds":1200}}}`))
	}))
	defer srv.Close()
	quota := NewOpenAIQuotaService(repo, nil, NewOpenAITokenProvider(repo, cache, nil), newQuotaRedirectingFactory(srv), nil)
	svc := &AccountUsageService{accountRepo: repo, openAIQuotaService: quota, cache: &UsageCache{}}

	response.Store(http.StatusUnauthorized)
	u, err := svc.getOpenAIUsage(ctx, account, true)
	require.NoError(t, err)
	require.Equal(t, "unauthenticated", u.ErrorCode)
	require.Contains(t, u.Error, "401")
	require.Equal(t, "passive", u.Source)
	require.Equal(t, 17.0, u.FiveHour.Utilization)
	require.True(t, u.UpdatedAt.Equal(stamp))
	require.Equal(t, []bool{true}, repo.auth)
	_, err = quota.QueryUsage(ctx, 100)
	require.Error(t, err)
	require.Equal(t, []bool{true, true}, repo.auth)

	account.Status = StatusError
	_, err = svc.getOpenAIUsage(ctx, account, false)
	require.NoError(t, err)
	require.Equal(t, int32(2), reads.Load())
	response.Store(http.StatusTooManyRequests)
	u, err = svc.getOpenAIUsage(ctx, account, true)
	require.NoError(t, err)
	require.Equal(t, "quota_refresh_failed", u.ErrorCode)
	require.Len(t, repo.auth, 2)

	response.Store(http.StatusOK)
	u, err = svc.getOpenAIUsage(ctx, account, true)
	require.NoError(t, err)
	require.Empty(t, u.ErrorCode)
	require.Equal(t, "active", u.Source)
	require.Equal(t, 26.0, u.FiveHour.Utilization)
	require.Equal(t, []bool{true, true, false}, repo.auth)
	require.Zero(t, details.Load())

	// Browsing an account with stale quota must never reach upstream.
	account.Status, account.Schedulable, account.Extra = StatusActive, false, nil
	usage, failures, err := svc.GetUsageBatch(ctx, []int64{100}, false)
	require.NoError(t, err)
	require.Empty(t, failures)
	require.Equal(t, "passive", usage[100].Source)
	require.Equal(t, int32(4), reads.Load())

	// Paused and abnormal accounts are both eligible for a background check.
	response.Store(http.StatusUnauthorized)
	svc.refreshOneQuota(ctx, 100)
	require.True(t, repo.auth[len(repo.auth)-1])
	account.Status = StatusError
	response.Store(http.StatusOK)
	svc.refreshOneQuota(ctx, 100)
	require.False(t, repo.auth[len(repo.auth)-1])
	require.Contains(t, repo.extraUpdates[100], "codex_5h_used_percent")
	require.False(t, account.Schedulable)
	require.Equal(t, int32(6), reads.Load())
	require.Zero(t, details.Load())
}
