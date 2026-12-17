//go:build unit

package service

// composite 账号池 per-attempt 平台策略的 service 侧单元测试：
//  1. CheckUserPlatformQuotaEligibilityForRequest：复现 CheckBillingEligibility 的
//     豁免条件（simple / 订阅），standard 模式下按平台拦截或放行；
//  2. CompositePoolAttemptChannelRestricted / CompositePoolAttemptChannelMapping：
//     attempt 局部 ctx（ResolvedTargetPlatform=选中平台）把渠道限制与映射作用域
//     收窄到选中平台——修复池请求无 resolved 时按 composite 分组跨平台行匹配而
//     绕过渠道映射/定价限制的缺陷。

import (
	"context"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
)

// ── CheckUserPlatformQuotaEligibilityForRequest ─────────────────────────────

func newPoolAttemptBillingService(repo UserPlatformQuotaRepository, cache BillingCache, runMode string) *BillingCacheService {
	cfg := &config.Config{RunMode: runMode}
	cfg.Billing.UserPlatformQuotaCacheTTLSeconds = 60
	return &BillingCacheService{
		cache:                 cache,
		cfg:                   cfg,
		userPlatformQuotaRepo: repo,
	}
}

func TestCheckUserPlatformQuotaEligibilityForRequest_SimpleModeSkips(t *testing.T) {
	// fakeZeroQuotaCache 在被查询时必然拦截（limit=0）：simple 模式必须跳过检查。
	fake := &fakeZeroQuotaCache{}
	s := newPoolAttemptBillingService(&fakeQuotaRepo{}, fake, config.RunModeSimple)

	err := s.CheckUserPlatformQuotaEligibilityForRequest(
		context.Background(), &User{ID: 42}, &Group{ID: 10, Platform: PlatformComposite}, nil, "openai")

	require.NoError(t, err)
	require.False(t, fake.called, "simple mode must not consult user×platform quota cache")
}

func TestCheckUserPlatformQuotaEligibilityForRequest_SubscriptionModeSkips(t *testing.T) {
	fake := &fakeZeroQuotaCache{}
	s := newPoolAttemptBillingService(&fakeQuotaRepo{}, fake, config.RunModeStandard)

	group := &Group{ID: 10, Platform: PlatformComposite, SubscriptionType: "subscription", Status: StatusActive}
	err := s.CheckUserPlatformQuotaEligibilityForRequest(
		context.Background(), &User{ID: 42}, group, &UserSubscription{Status: SubscriptionStatusActive}, "openai")

	require.NoError(t, err)
	require.False(t, fake.called, "subscription mode must bypass user×platform quota (same as CheckBillingEligibility)")
}

func TestCheckUserPlatformQuotaEligibilityForRequest_SubscriptionGroupWithoutSubscriptionChecks(t *testing.T) {
	// 订阅分组但 subscription 为 nil：与 CheckBillingEligibility 的 isSubscriptionMode
	// 判定一致（group.IsSubscriptionType() && subscription != nil），回落 standard 检查。
	fake := &fakeZeroQuotaCache{}
	s := newPoolAttemptBillingService(&fakeQuotaRepo{}, fake, config.RunModeStandard)

	group := &Group{ID: 10, Platform: PlatformComposite, SubscriptionType: "subscription", Status: StatusActive}
	err := s.CheckUserPlatformQuotaEligibilityForRequest(
		context.Background(), &User{ID: 42}, group, nil, "openai")

	require.ErrorIs(t, err, ErrUserPlatformDailyQuotaExhausted)
	require.True(t, fake.called)
}

func TestCheckUserPlatformQuotaEligibilityForRequest_StandardBlocksExhaustedPlatform(t *testing.T) {
	fake := &fakeZeroQuotaCache{}
	s := newPoolAttemptBillingService(&fakeQuotaRepo{}, fake, config.RunModeStandard)

	err := s.CheckUserPlatformQuotaEligibilityForRequest(
		context.Background(), &User{ID: 42}, &Group{ID: 10, Platform: PlatformComposite}, nil, "openai")

	require.ErrorIs(t, err, ErrUserPlatformDailyQuotaExhausted)
	require.True(t, fake.called, "standard mode must consult the user×platform quota cache")
}

func TestCheckUserPlatformQuotaEligibilityForRequest_StandardAllowsBelowLimit(t *testing.T) {
	dailyLimit := 5.0
	now := time.Now().UTC()
	cache := &fakeFullCache{entry: &UserPlatformQuotaCacheEntry{
		DailyUsageUSD:    1.0,
		DailyLimitUSD:    &dailyLimit,
		DailyWindowStart: &now,
		SchemaVersion:    UserPlatformQuotaCacheSchemaV1,
	}}
	s := newPoolAttemptBillingService(&fakeQuotaRepo{}, cache, config.RunModeStandard)

	err := s.CheckUserPlatformQuotaEligibilityForRequest(
		context.Background(), &User{ID: 42}, &Group{ID: 10, Platform: PlatformComposite}, nil, "openai")

	require.NoError(t, err)
}

func TestCheckUserPlatformQuotaEligibilityForRequest_EmptyPlatformAllows(t *testing.T) {
	fake := &fakeZeroQuotaCache{}
	s := newPoolAttemptBillingService(&fakeQuotaRepo{}, fake, config.RunModeStandard)

	err := s.CheckUserPlatformQuotaEligibilityForRequest(
		context.Background(), &User{ID: 42}, &Group{ID: 10, Platform: PlatformComposite}, nil, "")

	require.NoError(t, err)
	require.False(t, fake.called)
}

// ── CompositePoolAttemptChannelRestricted / CompositePoolAttemptChannelMapping ──

const poolAttemptGroupID = int64(4310)

func poolAttemptCtx(platform string) context.Context {
	return WithResolvedTargetPlatform(context.Background(), platform)
}

// ── deniedPlatforms selector 门（sticky / list） ─────────────────────────────
//
// 复审 A 收尾：deny 不得收缩候选池（候选池 immutable），而是经请求局部
// deniedPlatforms 在 selector list/sticky 门过滤；sticky 账号因所属平台被 deny
// 暂时排除时必须按 excluded 语义早退——不 delete 粘性绑定（即使该账号不在
// excludedIDs / failedAccountIDs 里）。

type compositePoolGateStickyCache struct {
	GatewayCache
	stickyID int64
	deletes  int
}

func (f *compositePoolGateStickyCache) GetSessionAccountID(context.Context, int64, string) (int64, error) {
	if f.stickyID > 0 {
		return f.stickyID, nil
	}
	return 0, ErrStickySessionNotFound
}

func (f *compositePoolGateStickyCache) SetSessionAccountID(context.Context, int64, string, int64, time.Duration) error {
	return nil
}

func (f *compositePoolGateStickyCache) RefreshSessionTTL(context.Context, int64, string, time.Duration) error {
	return nil
}

func (f *compositePoolGateStickyCache) DeleteSessionAccountID(context.Context, int64, string) error {
	f.deletes++
	return nil
}

type compositePoolGateAccountRepo struct {
	AccountRepository
	byID map[int64]*Account
}

func (f *compositePoolGateAccountRepo) GetByID(_ context.Context, id int64) (*Account, error) {
	if account, ok := f.byID[id]; ok {
		copy := *account
		return &copy, nil
	}
	return nil, nil
}

func (f *compositePoolGateAccountRepo) ListSchedulable(context.Context) ([]Account, error) {
	return f.listByPlatform(""), nil
}

func (f *compositePoolGateAccountRepo) ListSchedulableByGroupID(context.Context, int64) ([]Account, error) {
	return f.listByPlatform(""), nil
}

func (f *compositePoolGateAccountRepo) ListSchedulableByPlatform(_ context.Context, platform string) ([]Account, error) {
	return f.listByPlatform(platform), nil
}

func (f *compositePoolGateAccountRepo) ListSchedulableByGroupIDAndPlatform(_ context.Context, _ int64, platform string) ([]Account, error) {
	return f.listByPlatform(platform), nil
}

func (f *compositePoolGateAccountRepo) ListSchedulableUngroupedByPlatform(_ context.Context, platform string) ([]Account, error) {
	return f.listByPlatform(platform), nil
}

func (f *compositePoolGateAccountRepo) listByPlatform(platform string) []Account {
	out := make([]Account, 0, len(f.byID))
	for _, account := range f.byID {
		if platform == "" || account.Platform == platform {
			out = append(out, *account)
		}
	}
	return out
}

func newCompositePoolGateService() (*OpenAIGatewayService, *compositePoolGateStickyCache) {
	stickyCache := &compositePoolGateStickyCache{stickyID: 4333}
	// mapping 声明与 routes 夹具一致：池 claims 能力门按 mapping key 判定。
	credentials := map[string]any{
		"api_key":       "k",
		"base_url":      "https://deepseek-pool-fake.test/v1",
		"model_mapping": map[string]any{"deepseek-flash": "deepseek-chat"},
	}
	svc := &OpenAIGatewayService{
		cache: stickyCache,
		accountRepo: &compositePoolGateAccountRepo{byID: map[int64]*Account{
			4333: {ID: 4333, Platform: PlatformDeepseek, Type: AccountTypeAPIKey, Status: StatusActive, Schedulable: true, Concurrency: 4, Credentials: credentials},
			4334: {ID: 4334, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Status: StatusActive, Schedulable: true, Concurrency: 4},
		}},
		cfg: &config.Config{},
	}
	return svc, stickyCache
}

// sticky 账号 X（deepseek）在平台被 deny 时：早退返回 nil 且零 delete——即使 X 不在
// excludedIDs（即失败的不是 X 自己，而是同平台的兄弟账号 Y）。
func TestCompositePoolStickyGateSkipsDeniedPlatformWithoutDelete(t *testing.T) {
	svc, stickyCache := newCompositePoolGateService()
	groupID := int64(4330)
	base := WithCompositeCandidatePlatforms(context.Background(), []string{PlatformDeepseek, PlatformOpenAI})
	deniedCtx := WithCompositePoolDeniedPlatforms(base, []string{PlatformDeepseek})

	// 非空洞前提：同夹具下 X 可正常加载（排除"加载失败导致 nil"的假阳性）。
	fetched, err := svc.getSchedulableAccount(context.Background(), 4333)
	require.NoError(t, err)
	require.NotNil(t, fetched)
	require.Equal(t, PlatformDeepseek, fetched.Platform)

	account := svc.tryStickySessionHit(deniedCtx, &groupID, PlatformOpenAI, "sess-gate", "deepseek-flash", nil, false, 0, OpenAIEndpointCapabilityChatCompletions)
	require.Nil(t, account, "denied-platform sticky account must be temporarily skipped")
	require.Equal(t, 0, stickyCache.deletes, "temporary denial must not delete the sticky binding")
}

// list 门：denied 平台从 pool 桶与单平台桶中被过滤。
func TestCompositePoolListGateFiltersDeniedPlatforms(t *testing.T) {
	svc, _ := newCompositePoolGateService()
	groupID := int64(4330)
	base := WithCompositeCandidatePlatforms(context.Background(), []string{PlatformDeepseek, PlatformOpenAI})
	deniedCtx := WithCompositePoolDeniedPlatforms(base, []string{PlatformDeepseek})

	accounts, err := svc.listSchedulableAccountsForCompositePool(deniedCtx, &groupID, []string{PlatformDeepseek, PlatformOpenAI})
	require.NoError(t, err)
	for _, account := range accounts {
		require.NotEqual(t, PlatformDeepseek, account.Platform, "denied platform must be filtered from the pool list")
	}

	single, err := svc.listSchedulableAccountsSinglePlatform(deniedCtx, &groupID, PlatformDeepseek)
	require.NoError(t, err)
	require.Empty(t, single, "single-platform listing under a denied attempt ctx must return an empty bucket")

	// 对照：无 denied overlay 时两个平台桶都可用。
	accounts, err = svc.listSchedulableAccountsForCompositePool(base, &groupID, []string{PlatformDeepseek, PlatformOpenAI})
	require.NoError(t, err)
	platforms := map[string]bool{}
	for _, account := range accounts {
		platforms[account.Platform] = true
	}
	require.True(t, platforms[PlatformDeepseek] && platforms[PlatformOpenAI])
}
