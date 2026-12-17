//go:build unit

package service

import (
	"context"
	"math"
	"math/rand"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
)

// scheduleScenario 阶梯表测试场景：同一份场景既做断言也做与计费函数的对账。
type scheduleScenario struct {
	name          string
	model         string
	platform      string
	groupPlatform string
	group         *Group
	catalog       *PricingService
	wantErr       bool
	wantNil       bool
	wantBasis     ContextPricingBasis
	check         func(t *testing.T, s *ContextPricingSchedule)
}

func enabledGroup(platform string) *Group {
	return &Group{ID: 100, Platform: platform, LongContextPricingEnabled: true}
}

func disabledGroup(platform string) *Group {
	return &Group{ID: 100, Platform: platform, LongContextPricingEnabled: false}
}

func requireTier(t *testing.T, tier ContextPricingTier, min int, max *int, label string, input, output, cacheWrite, cacheRead *float64) {
	t.Helper()
	require.Equal(t, min, tier.MinTokens, "min")
	if max == nil {
		require.Nil(t, tier.MaxTokens, "max should be unbounded")
	} else {
		require.NotNil(t, tier.MaxTokens, "max")
		require.Equal(t, *max, *tier.MaxTokens, "max")
	}
	require.Equal(t, label, tier.Label, "label")
	requirePrice(t, input, tier.Input, "input")
	requirePrice(t, output, tier.Output, "output")
	requirePrice(t, cacheWrite, tier.CacheWrite, "cache_write")
	requirePrice(t, cacheRead, tier.CacheRead, "cache_read")
}

func requirePrice(t *testing.T, want, got *float64, field string) {
	t.Helper()
	if want == nil {
		require.Nil(t, got, field)
		return
	}
	require.NotNil(t, got, field)
	require.InDelta(t, *want, *got, 1e-15, field)
}

// mustCatalogFromJSON 走生产解析路径（含 above_XXXk 折算）构造目录 stub；场景表无 *testing.T，解析失败直接 panic。
func mustCatalogFromJSON(body string) *PricingService {
	s := &PricingService{}
	data, err := s.parsePricingData([]byte(body))
	if err != nil {
		panic(err)
	}
	s.pricingData = data
	return s
}

func openAILadderCatalog() *PricingService { return mustCatalogFromJSON(openAILadderCatalogJSON) }

func scheduleScenarios() []scheduleScenario {
	p := testPtrFloat64
	return []scheduleScenario{
		{
			name: "官方阶梯 gpt-5.4 整单两档", model: "gpt-5.4", platform: PlatformOpenAI, groupPlatform: PlatformOpenAI,
			group: enabledGroup(PlatformOpenAI), catalog: openAILadderCatalog(), wantBasis: ContextPricingBasisWholeRequest,
			check: func(t *testing.T, s *ContextPricingSchedule) {
				require.Len(t, s.Tiers, 2)
				requireTier(t, s.Tiers[0], 0, intPtr(272000), "≤272K", p(2.5e-6), p(15e-6), p(2.5e-6), p(0.25e-6))
				requireTier(t, s.Tiers[1], 272000, nil, ">272K", p(5e-6), p(22.5e-6), p(5e-6), p(0.5e-6))
			},
		},
		{
			name: "Grok 达到阈值即进高档", model: "grok-4.5", platform: PlatformGrok, groupPlatform: PlatformGrok,
			group: enabledGroup(PlatformGrok), wantBasis: ContextPricingBasisWholeRequest,
			check: func(t *testing.T, s *ContextPricingSchedule) {
				require.Len(t, s.Tiers, 2)
				requireTier(t, s.Tiers[0], 0, intPtr(199999), "<200K", p(2e-6), p(6e-6), nil, p(0.3e-6))
				requireTier(t, s.Tiers[1], 199999, nil, "≥200K", p(4e-6), p(12e-6), nil, p(0.6e-6))
			},
		},
		{
			name: "分组关闭阶梯只剩基础档", model: "gpt-5.4", platform: PlatformOpenAI, groupPlatform: PlatformOpenAI,
			group: disabledGroup(PlatformOpenAI), catalog: openAILadderCatalog(), wantBasis: ContextPricingBasisWholeRequest,
			check: func(t *testing.T, s *ContextPricingSchedule) {
				require.Len(t, s.Tiers, 1)
				requireTier(t, s.Tiers[0], 0, nil, "", p(2.5e-6), p(15e-6), p(2.5e-6), p(0.25e-6))
			},
		},
		{
			name: "官方参考价（无分组）带目录阶梯", model: "gpt-5.4", platform: "", groupPlatform: PlatformOpenAI,
			group: nil, catalog: openAILadderCatalog(), wantBasis: ContextPricingBasisWholeRequest,
			check: func(t *testing.T, s *ContextPricingSchedule) {
				require.Len(t, s.Tiers, 2)
				requireTier(t, s.Tiers[1], 272000, nil, ">272K", p(5e-6), p(22.5e-6), p(5e-6), p(0.5e-6))
			},
		},
		{
			name: "分组价卡之上叠加官方阶梯", model: "gpt-5.4", platform: PlatformOpenAI, groupPlatform: PlatformOpenAI,
			group: &Group{ID: 100, Platform: PlatformOpenAI, LongContextPricingEnabled: true, ModelPricing: []GroupModelPricing{{
				Models: []string{"gpt-5.4"}, BillingMode: BillingModeToken, InputPrice: p(1e-6),
			}}},
			catalog:   openAILadderCatalog(),
			wantBasis: ContextPricingBasisWholeRequest,
			check: func(t *testing.T, s *ContextPricingSchedule) {
				require.Len(t, s.Tiers, 2)
				requirePrice(t, p(1e-6), s.Tiers[0].Input, "input")
				requirePrice(t, p(2e-6), s.Tiers[1].Input, "input")
				requirePrice(t, p(22.5e-6), s.Tiers[1].Output, "output")
			},
		},
		{
			name: "Gemini 目录阶梯整单换档", model: "gemini-2.5-pro", platform: PlatformGemini, groupPlatform: PlatformGemini,
			group: enabledGroup(PlatformGemini), catalog: mustCatalogFromJSON(geminiLadderCatalogJSON), wantBasis: ContextPricingBasisWholeRequest,
			check: func(t *testing.T, s *ContextPricingSchedule) {
				require.Len(t, s.Tiers, 2)
				// 缓存写入按标准输入价，与 input 一同整单换档
				requireTier(t, s.Tiers[0], 0, intPtr(200000), "≤200K", p(1.25e-6), p(10e-6), p(1.25e-6), p(0.125e-6))
				requireTier(t, s.Tiers[1], 200000, nil, ">200K", p(2.5e-6), p(15e-6), p(2.5e-6), p(0.25e-6))
			},
		},
		{
			name: "Gemini 分组关闭时无阶梯", model: "gemini-2.5-pro", platform: PlatformGemini, groupPlatform: PlatformGemini,
			group: disabledGroup(PlatformGemini), catalog: mustCatalogFromJSON(geminiLadderCatalogJSON), wantBasis: ContextPricingBasisWholeRequest,
			check: func(t *testing.T, s *ContextPricingSchedule) {
				require.Len(t, s.Tiers, 1)
			},
		},
		{
			name: "Gemini 目录无阶梯字段时开关开启也无阶梯", model: "gemini-2.5-pro", platform: PlatformGemini, groupPlatform: PlatformGemini,
			group: enabledGroup(PlatformGemini), catalog: geminiCatalogStub(), wantBasis: ContextPricingBasisWholeRequest,
			check: func(t *testing.T, s *ContextPricingSchedule) {
				require.Len(t, s.Tiers, 1)
			},
		},
		{
			name: "Gemini 官方参考价与目录数据同源", model: "gemini-2.5-pro", platform: "", groupPlatform: PlatformGemini,
			group: nil, catalog: mustCatalogFromJSON(geminiLadderCatalogJSON), wantBasis: ContextPricingBasisWholeRequest,
			check: func(t *testing.T, s *ContextPricingSchedule) {
				require.Len(t, s.Tiers, 2)
			},
		},
		{
			name: "gpt-5.6 缺 cache_write 时按策略补 1.25 倍并带阶梯", model: "gpt-5.6-sol", platform: PlatformOpenAI, groupPlatform: PlatformOpenAI,
			group: enabledGroup(PlatformOpenAI),
			catalog: mustCatalogFromJSON(`{"gpt-5.6-sol": {"litellm_provider": "openai", "mode": "chat",
				"input_cost_per_token": 5e-06, "output_cost_per_token": 3e-05, "cache_read_input_token_cost": 5e-07,
				"input_cost_per_token_above_272k_tokens": 1e-05,
				"output_cost_per_token_above_272k_tokens": 4.5e-05,
				"cache_read_input_token_cost_above_272k_tokens": 1e-06}}`),
			wantBasis: ContextPricingBasisWholeRequest,
			check: func(t *testing.T, s *ContextPricingSchedule) {
				require.Len(t, s.Tiers, 2)
				requireTier(t, s.Tiers[0], 0, intPtr(272000), "≤272K", p(5e-6), p(30e-6), p(6.25e-6), p(0.5e-6))
				requireTier(t, s.Tiers[1], 272000, nil, ">272K", p(10e-6), p(45e-6), p(12.5e-6), p(1e-6))
			},
		},
		{
			name: "无任何定价来源报错", model: "unknown-model-xyz", platform: PlatformOpenAI, groupPlatform: PlatformOpenAI,
			group: enabledGroup(PlatformOpenAI), wantErr: true,
		},
	}
}

func newScheduleTestEnv(t *testing.T, sc scheduleScenario) (*BillingService, *ModelPricingResolver) {
	t.Helper()
	return newTokenCostTestEnv(t, sc.catalog)
}

func TestResolveContextPricingSchedule_Scenarios(t *testing.T) {
	for _, sc := range scheduleScenarios() {
		t.Run(sc.name, func(t *testing.T) {
			bs, resolver := newScheduleTestEnv(t, sc)
			sched, err := bs.ResolveContextPricingSchedule(context.Background(), resolver, ContextPricingScheduleInput{
				Model: sc.model, Group: sc.group, Platform: sc.platform,
			})
			if sc.wantErr {
				require.Error(t, err)
				require.Nil(t, sched)
				return
			}
			require.NoError(t, err)
			if sc.wantNil {
				require.Nil(t, sched)
				return
			}
			require.NotNil(t, sched)
			require.Equal(t, sc.wantBasis, sched.Basis)
			require.NotEmpty(t, sched.Tiers)
			require.Zero(t, sched.Tiers[0].MinTokens, "首档从 0 起")
			for i := 1; i < len(sched.Tiers); i++ {
				require.NotNil(t, sched.Tiers[i-1].MaxTokens)
				require.Equal(t, *sched.Tiers[i-1].MaxTokens, sched.Tiers[i].MinTokens, "档位连续")
				require.Less(t, sched.Tiers[i-1].MinTokens, sched.Tiers[i].MinTokens, "档位按上下文升序")
			}
			if len(sched.Tiers) > 1 {
				for i, tier := range sched.Tiers {
					require.NotEmpty(t, tier.Label, "多档时每档都有标签 #%d", i)
				}
				require.Nil(t, sched.Tiers[len(sched.Tiers)-1].MaxTokens, "末档无上限")
			}
			if sc.check != nil {
				sc.check(t, sched)
			}
		})
	}
}

func TestResolveContextPricingSchedule_NilResolver(t *testing.T) {
	bs := NewBillingService(&config.Config{}, nil)
	sched, err := bs.ResolveContextPricingSchedule(context.Background(), nil, ContextPricingScheduleInput{Model: "gpt-5.4"})
	require.Error(t, err)
	require.Nil(t, sched)
}

// --- 对账：阶梯表推算的费用必须等于真实计费函数 ---

type tokenKind int

const (
	kindInput tokenKind = iota
	kindOutput
	kindCacheRead
	kindCacheWrite
)

func tierPrice(tier ContextPricingTier, kind tokenKind) float64 {
	var p *float64
	switch kind {
	case kindInput:
		p = tier.Input
	case kindOutput:
		p = tier.Output
	case kindCacheRead:
		p = tier.CacheRead
	case kindCacheWrite:
		p = tier.CacheWrite
	}
	if p == nil {
		return 0
	}
	return *p
}

func tierAt(tiers []ContextPricingTier, contextTokens int) ContextPricingTier {
	for _, tier := range tiers {
		if contextTokens > tier.MinTokens && (tier.MaxTokens == nil || contextTokens <= *tier.MaxTokens) {
			return tier
		}
	}
	return tiers[len(tiers)-1]
}

// expectedCostFromSchedule 按阶梯表推算 contextTokens 个某类 token 的费用：
// 整单基准取所在档单价 × 全量。
func expectedCostFromSchedule(s *ContextPricingSchedule, kind tokenKind, contextTokens int) float64 {
	return float64(contextTokens) * tierPrice(tierAt(s.Tiers, contextTokens), kind)
}

func TestResolveContextPricingSchedule_ParityWithBilling(t *testing.T) {
	const outputProbe = 1000
	rng := rand.New(rand.NewSource(20260823))
	for _, sc := range scheduleScenarios() {
		if sc.wantErr || sc.wantNil {
			continue
		}
		t.Run(sc.name, func(t *testing.T) {
			bs, resolver := newScheduleTestEnv(t, sc)
			ctx := context.Background()
			if sc.platform != "" {
				ctx = WithResolvedTargetPlatform(ctx, sc.platform)
			}
			sched, err := bs.ResolveContextPricingSchedule(ctx, resolver, ContextPricingScheduleInput{
				Model: sc.model, Group: sc.group, Platform: sc.platform,
			})
			require.NoError(t, err)
			require.NotNil(t, sched)

			// 消费方视角重建同一份计费请求（与网关一致）。
			pricingInput := PricingInput{Model: sc.model, Group: sc.group}
			if sc.group != nil {
				gid := sc.group.ID
				pricingInput.GroupID = &gid
			}
			resolved := resolver.Resolve(ctx, pricingInput)
			cost := func(tokens UsageTokens) float64 {
				bd, err := bs.CalculateTokenCostForRequest(TokenCostRequest{
					Ctx: ctx, Model: sc.model, Group: sc.group, Tokens: tokens, RateMultiplier: 1,
					Resolver: resolver, Resolved: resolved,
				})
				require.NoError(t, err)
				return bd.ActualCost
			}

			probes := []int{1, 2, 999, 1000, 1001, 10_000_000}
			for _, tier := range sched.Tiers {
				for _, b := range []*int{tier.MaxTokens} {
					if b == nil {
						continue
					}
					probes = append(probes, *b-1, *b, *b+1)
				}
			}
			for i := 0; i < 8; i++ {
				probes = append(probes, 1+rng.Intn(3_000_000))
			}

			for _, c := range probes {
				if c <= 0 {
					continue
				}
				assertCostClose(t, expectedCostFromSchedule(sched, kindInput, c), cost(UsageTokens{InputTokens: c}), "input@%d", c)
				assertCostClose(t, expectedCostFromSchedule(sched, kindCacheRead, c), cost(UsageTokens{CacheReadTokens: c}), "cache_read@%d", c)
				assertCostClose(t, expectedCostFromSchedule(sched, kindCacheWrite, c), cost(UsageTokens{CacheCreationTokens: c}), "cache_write@%d", c)
				wantOutput := float64(outputProbe) * tierPrice(tierAt(sched.Tiers, c), kindOutput)
				gotOutput := cost(UsageTokens{InputTokens: c, OutputTokens: outputProbe}) - cost(UsageTokens{InputTokens: c})
				assertCostClose(t, wantOutput, gotOutput, "output@%d", c)
			}
		})
	}
}

func assertCostClose(t *testing.T, want, got float64, format string, args ...any) {
	t.Helper()
	tolerance := 1e-12 + 1e-9*math.Abs(want)
	require.InDeltaf(t, want, got, tolerance, format, args...)
}
