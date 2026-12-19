package service

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestLiteAutoConcurrencyAccountSettings(t *testing.T) {
	for _, tt := range []struct {
		name             string
		extra            map[string]any
		saved, effective int
		invalid          bool
	}{
		{"legacy", nil, 10, 0, false},
		{"default", nil, 0, 0, false},
		{"auto", map[string]any{ConcurrencyModeKey: "auto"}, 7, 0, false},
		{"fixed", map[string]any{ConcurrencyModeKey: "fixed"}, 7, 7, false},
		{"invalid mode", map[string]any{ConcurrencyModeKey: "other"}, 1, 0, true},
		{"invalid fixed limit", map[string]any{ConcurrencyModeKey: "fixed"}, 0, 0, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			a, err := buildAccountForCreate(&CreateAccountInput{Platform: PlatformOpenAI, Type: AccountTypeOAuth, Concurrency: tt.saved}, tt.extra)
			if tt.invalid {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tt.effective, a.ConcurrencyLimit())
			require.Equal(t, tt.saved, a.Concurrency)
		})
	}
}

type liteBusyAccountCache struct {
	schedulerTestConcurrencyCache
	busy int64
}

func (c *liteBusyAccountCache) AcquireLeastBusyAccount(_ context.Context, candidates []AccountWithConcurrency, _ string) (int64, error) {
	for _, candidate := range candidates {
		if candidate.ID != c.busy {
			return candidate.ID, nil
		}
	}
	return candidates[0].ID, nil
}

func TestLiteAutomaticSessionSpillover(t *testing.T) {
	ctx := context.Background()
	now := time.Now()
	account := func(id int64, weekly, short time.Duration) Account {
		return Account{
			ID: id, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Status: StatusActive, Schedulable: true, Priority: 1,
			Extra: map[string]any{
				"codex_7d_reset_at": now.Add(weekly).Format(time.RFC3339),
				"codex_5h_reset_at": now.Add(short).Format(time.RFC3339),
			},
		}
	}
	accounts := []Account{account(1, 2*time.Hour, time.Minute), account(2, time.Hour, 2*time.Minute)}
	slots := &liteBusyAccountCache{}
	svc := &OpenAIGatewayService{
		cfg: newSchedulerTestOpenAIWSV2Config(), cache: &schedulerTestGatewayCache{},
		accountRepo: schedulerTestOpenAIAccountRepo{accounts: accounts}, concurrencyService: NewConcurrencyService(slots),
	}
	req := OpenAIAccountScheduleRequest{Platform: PlatformOpenAI, RequiredTransport: OpenAIUpstreamTransportAny, SessionHash: "chat"}
	check := func(served, bound int64) {
		t.Helper()
		selected, _, handled, err := svc.selectAutomaticConcurrency(ctx, req)
		require.NoError(t, err)
		require.True(t, handled)
		require.NotNil(t, selected)
		require.True(t, selected.Acquired)
		defer selected.ReleaseFunc()
		require.Equal(t, served, selected.Account.ID)
		checkBinding := func() {
			t.Helper()
			id, err := svc.getStickySessionAccountID(ctx, nil, req.SessionHash)
			require.NoError(t, err)
			require.Equal(t, bound, id)
		}
		checkBinding()
		require.NoError(t, svc.BindSelectedSession(ctx, nil, req.SessionHash, selected))
		checkBinding()
	}
	check(2, 2) // A new conversation prefers the earlier weekly reset.
	accounts[0].Extra["codex_7d_reset_at"] = accounts[1].Extra["codex_7d_reset_at"]
	check(2, 2) // The existing binding wins over an earlier short reset.
	slots.busy = 2
	check(1, 2)
	slots.busy = 0
	require.NoError(t, svc.getOpenAIWSStateStore().BindResponseAccount(ctx, 0, "resp_spill", 1, time.Hour))
	req.PreviousResponseID = "resp_spill"
	check(1, 2) // A continuation stays on its response owner.
	req.PreviousResponseID = ""
	check(2, 2)
	req.SessionHash = "another"
	check(1, 1) // Equal weekly resets fall back to the earlier short reset.
	accounts[1].Priority = 0
	check(2, 2) // An intentional change of priority takes precedence.
	accounts[1].Extra["codex_5h_used_percent"] = 100
	check(1, 1) // Exhaustion allows rebinding.
	accounts[1].Extra["codex_5h_reset_at"] = now.Add(-time.Minute).Format(time.RFC3339)
	check(2, 2)
	accounts[1].Schedulable = false
	check(1, 1)
}
