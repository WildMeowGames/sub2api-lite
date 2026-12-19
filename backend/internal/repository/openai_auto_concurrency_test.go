package repository

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
)

type liteConcurrencyAccounts struct {
	service.AccountRepository
	rows []service.Account
}

func (r liteConcurrencyAccounts) ListSchedulableUngroupedByPlatform(context.Context, string) ([]service.Account, error) {
	return append([]service.Account(nil), r.rows...), nil
}

func (r liteConcurrencyAccounts) GetByID(_ context.Context, id int64) (*service.Account, error) {
	for _, a := range r.rows {
		if a.ID == id {
			return &a, nil
		}
	}
	return nil, service.ErrAccountNotFound
}

func liteAccount(id int64, fixed int) service.Account {
	a := service.Account{ID: id, Platform: service.PlatformOpenAI, Type: service.AccountTypeAPIKey,
		Status: service.StatusActive, Schedulable: true, Priority: int(id), Concurrency: 1}
	if fixed > 0 {
		a.Extra = map[string]any{service.ConcurrencyModeKey: "fixed"}
		a.Concurrency = fixed
	}
	return a
}

type liteConcurrencyTest struct {
	gateway  *service.OpenAIGatewayService
	cache    service.ConcurrencyCache
	bindings service.GatewayCache
	db       *redis.Client
}

type liteConcurrencySnapshot struct {
	service.SchedulerCache
	rows []service.Account
}

func (s liteConcurrencySnapshot) GetSnapshot(context.Context, service.SchedulerBucket) ([]*service.Account, bool, error) {
	rows := make([]*service.Account, 0, len(s.rows))
	for i := range s.rows {
		rows = append(rows, &s.rows[i])
	}
	return rows, true, nil
}

func (s liteConcurrencySnapshot) GetAccount(ctx context.Context, id int64) (*service.Account, error) {
	return liteConcurrencyAccounts{rows: s.rows}.GetByID(ctx, id)
}

func newLiteConcurrencyTest(t *testing.T, rows ...service.Account) *liteConcurrencyTest {
	t.Helper()
	return liteConcurrencyWithSnapshot(t, rows, nil)
}

func liteConcurrencyWithSnapshot(t *testing.T, rows, snapshot []service.Account) *liteConcurrencyTest {
	t.Helper()
	server := miniredis.RunT(t)
	db := redis.NewClient(&redis.Options{Addr: server.Addr()})
	t.Cleanup(func() { _ = db.Close() })
	cache, bindings := NewConcurrencyCache(db, 15, 0), NewGatewayCache(db)
	cfg := &config.Config{}
	cfg.Gateway.Scheduling.LoadBatchEnabled = true
	cfg.Gateway.Scheduling.StickySessionMaxWaiting = 3
	cfg.Gateway.Scheduling.StickySessionWaitTimeout = 45 * time.Second
	cfg.Gateway.OpenAIWS.StickyResponseIDTTLSeconds = 3600
	accounts := liteConcurrencyAccounts{rows: rows}
	var scheduler *service.SchedulerSnapshotService
	if snapshot != nil {
		scheduler = service.NewSchedulerSnapshotService(liteConcurrencySnapshot{rows: snapshot}, nil, accounts, nil, cfg)
	}
	gateway := service.NewOpenAIGatewayService(accounts,
		nil, nil, nil, nil, nil, bindings, cfg, scheduler, service.NewConcurrencyService(cache),
		nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil)
	return &liteConcurrencyTest{gateway: gateway, cache: cache, bindings: bindings, db: db}
}

func (h *liteConcurrencyTest) selectAccount(ctx context.Context, session, prev string, excluded map[int64]struct{}) (*service.AccountSelectionResult, error) {
	sel, _, err := h.gateway.SelectAccountWithScheduler(ctx, nil, prev, session, "gpt-4o", excluded, service.OpenAIUpstreamTransportAny, false)
	return sel, err
}

func (h *liteConcurrencyTest) take(t *testing.T, session, prev string) *service.AccountSelectionResult {
	t.Helper()
	sel, err := h.selectAccount(t.Context(), session, prev, nil)
	require.NoError(t, err)
	require.NotNil(t, sel)
	require.True(t, sel.Acquired)
	t.Cleanup(sel.ReleaseFunc)
	return sel
}

func (h *liteConcurrencyTest) counts(t *testing.T, want ...int) {
	t.Helper()
	for i, n := range want {
		got, err := h.cache.GetAccountConcurrency(t.Context(), int64(i+1))
		require.NoError(t, err)
		require.Equal(t, n, got, "account %d", i+1)
	}
}

func TestLiteAutoConcurrencyBurst(t *testing.T) {
	for _, n := range []int{2, 5, 6, 31, 100} {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			h := newLiteConcurrencyTest(t, liteAccount(1, 0), liteAccount(2, 0), liteAccount(3, 0), liteAccount(4, 0), liteAccount(5, 0))
			start := make(chan struct{})
			var wg sync.WaitGroup
			slots := make([]*service.AccountSelectionResult, n)
			errs := make([]error, n)
			for i := range n {
				wg.Go(func() {
					<-start
					slots[i], errs[i] = h.selectAccount(t.Context(), fmt.Sprintf("new-%d", i), "", nil)
				})
			}
			close(start)
			wg.Wait()
			for i, sel := range slots {
				require.NoError(t, errs[i])
				require.NotNil(t, sel)
				require.True(t, sel.Acquired)
			}
			want := make([]int, 5)
			for i := range n {
				want[i%5]++
			}
			h.counts(t, want...)
			for _, slot := range slots {
				slot.ReleaseFunc()
			}
			h.counts(t, 0, 0, 0, 0, 0)
		})
	}
}

func TestLiteAutoConcurrencyStickyAndOwner(t *testing.T) {
	h := newLiteConcurrencyTest(t, liteAccount(1, 0), liteAccount(2, 0))
	first := h.take(t, "A", "")
	require.EqualValues(t, 1, first.Account.ID)
	second := h.take(t, "A", "")
	require.EqualValues(t, 1, second.Account.ID)
	h.counts(t, 2, 0)
	second.ReleaseFunc()
	require.NoError(t, service.NewOpenAIWSStateStore(h.bindings).BindResponseAccount(t.Context(), 0, "resp_keep", 1, time.Hour))
	owner := h.take(t, "B", "resp_keep")
	require.EqualValues(t, 1, owner.Account.ID)
	h.counts(t, 2, 0)
	third := h.take(t, "B", "")
	require.EqualValues(t, 2, third.Account.ID)
	owner.ReleaseFunc()
	first.ReleaseFunc()
	h.counts(t, 0, 1)
	require.EqualValues(t, 1, h.take(t, "B", "").Account.ID)
}

func TestLiteAutoConcurrencyUnavailableAndTies(t *testing.T) {
	paused, limited, disabled, unsupported := liteAccount(1, 0), liteAccount(2, 0), liteAccount(3, 0), liteAccount(4, 0)
	paused.Schedulable = false
	future, now, old := time.Now().Add(time.Hour), time.Now(), time.Now().Add(-time.Hour)
	limited.RateLimitResetAt = &future
	disabled.Status = service.StatusError
	unsupported.Credentials = map[string]any{"model_mapping": map[string]any{"other-model": "other-model"}}
	a, b, c := liteAccount(5, 0), liteAccount(6, 0), liteAccount(7, 0)
	a.LastUsedAt, b.LastUsedAt, b.Priority = &now, &old, a.Priority
	h := newLiteConcurrencyTest(t, paused, limited, disabled, unsupported, a, b, c)
	require.EqualValues(t, 6, h.take(t, "", "").Account.ID)
	require.EqualValues(t, 5, h.take(t, "", "").Account.ID)
	require.EqualValues(t, 7, h.take(t, "", "").Account.ID)
	h.counts(t, 0, 0, 0, 0, 1, 1, 1)
	_, err := h.selectAccount(t.Context(), "", "", map[int64]struct{}{5: {}, 6: {}, 7: {}})
	require.Error(t, err)
	h.counts(t, 0, 0, 0, 0, 1, 1, 1)
}

func TestLiteAutoConcurrencyMixed(t *testing.T) {
	h := newLiteConcurrencyTest(t, liteAccount(1, 1), liteAccount(2, 0), liteAccount(3, 0))
	for range 14 {
		h.take(t, "same", "")
	}
	h.counts(t, 1, 7, 6)
}

func TestLiteAutoConcurrencyFixedOnly(t *testing.T) {
	h := newLiteConcurrencyTest(t, liteAccount(1, 2), liteAccount(2, 1))
	first := h.take(t, "fixed", "")
	second := h.take(t, "fixed", "")
	require.Equal(t, first.Account.ID, second.Account.ID)
	h.counts(t, 2, 0)
	sel, err := h.selectAccount(t.Context(), "fixed", "", nil)
	require.NoError(t, err)
	require.False(t, sel.Acquired)
	require.NotNil(t, sel.WaitPlan)
	require.Equal(t, 2, sel.WaitPlan.MaxConcurrency)
	h.counts(t, 2, 0)
}

func TestLiteAutoConcurrencyLiveExpiryAndRetry(t *testing.T) {
	h := newLiteConcurrencyTest(t, liteAccount(1, 0), liteAccount(2, 0))
	ctx := t.Context()
	require.NoError(t, h.db.ZAdd(ctx, liveAccountSlotKey(1), redis.Z{Score: float64(time.Now().Unix()), Member: "live"}).Err())
	require.NoError(t, h.db.ZAdd(ctx, accountSlotKey(2), redis.Z{Score: 1, Member: "expired"}).Err())
	cache, ok := h.cache.(service.LeastBusyAccountCache)
	require.True(t, ok)
	for range 2 {
		id, err := cache.AcquireLeastBusyAccount(ctx, []service.AccountWithConcurrency{{ID: 1}, {ID: 2}}, "retry")
		require.NoError(t, err)
		require.EqualValues(t, 2, id)
	}
	h.counts(t, 1, 1)
	require.Equal(t, "fixed", filterSchedulerExtra(liteAccount(1, 1).Extra)[service.ConcurrencyModeKey])
}

func TestLiteAutoConcurrencyFixedOwnerWaitsWhileOtherAccountsAreIdle(t *testing.T) {
	h := newLiteConcurrencyTest(t, liteAccount(1, 1), liteAccount(2, 0))
	ctx := t.Context()
	require.EqualValues(t, 1, h.take(t, "A", "").Account.ID)
	require.NoError(t, service.NewOpenAIWSStateStore(h.bindings).BindResponseAccount(ctx, 0, "resp_pinned", 1, time.Hour))
	sel, err := h.selectAccount(ctx, "B", "resp_pinned", nil)
	require.NoError(t, err)
	require.NotNil(t, sel.WaitPlan)
	require.EqualValues(t, 1, sel.WaitPlan.AccountID)
	require.Equal(t, 1, sel.WaitPlan.MaxConcurrency)
	h.counts(t, 1, 0)
	_, err = h.selectAccount(ctx, "B", "resp_pinned", map[int64]struct{}{1: {}})
	require.ErrorIs(t, err, service.ErrNoAvailableAccounts)
	h.counts(t, 1, 0)
	movable, _, err := h.gateway.SelectAccountWithSchedulerForCapability(ctx, nil, "resp_pinned", "B", "gpt-4o", nil, service.OpenAIUpstreamTransportAny, "", false, true, true)
	require.NoError(t, err)
	require.EqualValues(t, 2, movable.Account.ID)
	movable.ReleaseFunc()
}

func TestLiteAutoConcurrencyReusesReleasedSlotAndRejectsFullFixed(t *testing.T) {
	h := newLiteConcurrencyTest(t, liteAccount(1, 1), liteAccount(2, 2), liteAccount(3, 0))
	released := h.take(t, "A", "")
	for range 8 {
		h.take(t, "B", "")
	}
	h.counts(t, 1, 2, 6)
	released.ReleaseFunc()
	require.EqualValues(t, 1, h.take(t, "B", "").Account.ID)
	h.counts(t, 1, 2, 6)
	// The public load-aware selector must also count auto slots and release after cancellation.
	ctx, cancel := context.WithCancel(t.Context())
	sel, err := h.gateway.SelectAccountWithLoadAwareness(ctx, nil, "C", "gpt-4o", nil)
	require.NoError(t, err)
	require.EqualValues(t, 3, sel.Account.ID)
	cancel()
	sel.ReleaseFunc()
	sel.ReleaseFunc()
	h.counts(t, 1, 2, 6)
}

func TestLiteAutoConcurrencyStaleSnapshot(t *testing.T) {
	old := []service.Account{liteAccount(1, 0), liteAccount(2, 0), liteAccount(3, 0)}
	current := append([]service.Account(nil), old...)
	current[0].Schedulable = false
	current[1] = liteAccount(2, 1)
	h := liteConcurrencyWithSnapshot(t, current, old)
	first := h.take(t, "A", "")
	require.EqualValues(t, 2, first.Account.ID)
	require.Equal(t, 1, first.Account.ConcurrencyLimit())
	h.take(t, "B", "")
	h.take(t, "C", "")
	h.counts(t, 0, 1, 2)
}

func TestLiteAutoConcurrencySessionTolerance(t *testing.T) {
	a, b := liteAccount(1, 0), liteAccount(2, 0)
	b.Priority = a.Priority
	h := newLiteConcurrencyTest(t, a, b)
	first := h.take(t, "A", "")
	require.EqualValues(t, 1, first.Account.ID)
	newSession := h.take(t, "B", "")
	require.EqualValues(t, 2, newSession.Account.ID)
	newSession.ReleaseFunc()

	// A one-request gap is tolerated only for an existing binding.
	second := h.take(t, "A", "")
	require.EqualValues(t, 1, second.Account.ID)
	spill := h.take(t, "A", "")
	require.EqualValues(t, 2, spill.Account.ID)
	h.counts(t, 2, 1)
	spill.ReleaseFunc()
	second.ReleaseFunc()
	require.EqualValues(t, 1, h.take(t, "A", "").Account.ID)
	h.counts(t, 2, 0)
}

func TestLiteAutoConcurrencySessionPriorityAndRetry(t *testing.T) {
	h := newLiteConcurrencyTest(t, liteAccount(1, 0), liteAccount(2, 0))
	cache, ok := h.cache.(service.LeastBusyAccountCache)
	require.True(t, ok)
	ctx := t.Context()
	// The bound account is busier and ranks behind the manual priority.
	candidates := []service.AccountWithConcurrency{{ID: 1}, {ID: 2, SessionOwner: true}}
	require.NoError(t, h.db.ZAdd(ctx, liveAccountSlotKey(2), redis.Z{Score: float64(time.Now().Unix()), Member: "live"}).Err())
	id, err := cache.AcquireLeastBusyAccount(ctx, candidates, "original")
	require.NoError(t, err)
	require.EqualValues(t, 1, id)
	// Retrying after a priority change must keep the original request's slot.
	candidates[0], candidates[1] = candidates[1], candidates[0]
	id, err = cache.AcquireLeastBusyAccount(ctx, candidates, "original")
	require.NoError(t, err)
	require.EqualValues(t, 1, id)
	h.counts(t, 1, 1)
}

func TestLiteAutoConcurrencyLiveCardsAndContinuation(t *testing.T) {
	ctx := t.Context()
	a, b := liteAccount(1, 0), liteAccount(2, 0)
	b.Priority = a.Priority
	now := time.Now()
	a.Extra = map[string]any{"codex_7d_reset_at": now.Add(time.Hour).Format(time.RFC3339)}
	b.Extra = map[string]any{"codex_7d_reset_at": now.Add(2 * time.Hour).Format(time.RFC3339)}
	h := newLiteConcurrencyTest(t, a, b)
	check := func(first, second int) {
		t.Helper()
		live, err := h.cache.GetAccountConcurrencyBatch(ctx, []int64{1, 2})
		require.NoError(t, err)
		require.Equal(t, map[int64]int{1: first, 2: second}, live)
	}
	bind := func(session, prev string, expected int64) *service.AccountSelectionResult {
		t.Helper()
		sel := h.take(t, session, prev)
		require.Equal(t, expected, sel.Account.ID)
		require.NoError(t, h.gateway.BindSelectedSession(ctx, nil, session, sel))
		return sel
	}
	check(0, 0)
	first := bind("thread", "", 1)
	fresh := bind("new", "", 2)
	check(1, 1)
	fresh.ReleaseFunc()
	second := bind("thread", "", 1)
	spill := bind("thread", "", 2)
	check(2, 1)
	require.NoError(t, service.NewOpenAIWSStateStore(h.bindings).BindResponseAccount(ctx, 0, "resp_live", 2, time.Hour))
	spill.ReleaseFunc()
	second.ReleaseFunc()
	first.ReleaseFunc()
	check(0, 0)
	continuation := bind("thread", "resp_live", 2)
	check(0, 1)
	continuation.ReleaseFunc()
	// Following the response owner must not permanently move the conversation.
	next := bind("thread", "", 1)
	check(1, 0)
	next.ReleaseFunc()
	check(0, 0)
}
