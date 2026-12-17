//go:build unit

package service

import (
	"context"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
)

func newTestBillingServiceWithPrices(prices map[string]*ModelPricing) *BillingService {
	return &BillingService{
		fallbackPrices: prices,
	}
}

func TestTryModelFilePricing_Success(t *testing.T) {
	bs := newTestBillingServiceWithPrices(map[string]*ModelPricing{
		"claude-sonnet-4": {
			InputPricePerToken:  0.001,
			OutputPricePerToken: 0.002,
		},
	})
	tokens := UsageTokens{InputTokens: 100, OutputTokens: 50}
	result := tryModelFilePricing(bs, "claude-sonnet-4", tokens, "", time.Time{}, true)
	require.NotNil(t, result)
	// 100*0.001 + 50*0.002 = 0.1 + 0.1 = 0.2
	require.InDelta(t, 0.2, *result, 1e-12)
}

func TestTryModelFilePricing_Fable51HasNoImplicitReasoningMultiplier(t *testing.T) {
	bs := newTestBillingServiceWithPrices(map[string]*ModelPricing{
		"claude-fable-5-1": {InputPricePerToken: 0.001},
	})
	tokens := UsageTokens{InputTokens: 100}
	standard := tryModelFilePricing(bs, "claude-fable-5-1", tokens, "", time.Time{}, true, "xhigh")
	max := tryModelFilePricing(bs, "claude-fable-5-1", tokens, "", time.Time{}, true, "max")
	require.NotNil(t, standard)
	require.NotNil(t, max)
	require.Equal(t, *standard, *max)
}

func TestTryModelFilePricing_AppliesLongContextPricing(t *testing.T) {
	bs := newTestBillingServiceWithPrices(map[string]*ModelPricing{
		"gpt-5.6-sol": {
			InputPricePerToken:          0.001,
			OutputPricePerToken:         0.002,
			CacheReadPricePerToken:      0.0001,
			LongContextInputThreshold:   100,
			LongContextInputMultiplier:  2,
			LongContextOutputMultiplier: 1.5,
		},
	})
	tokens := UsageTokens{InputTokens: 101, OutputTokens: 10, CacheReadTokens: 5}

	result := tryModelFilePricing(bs, "gpt-5.6-sol", tokens, "", time.Time{}, true)

	require.NotNil(t, result)
	// Input and cache-read use the 2x input tier; output uses the 1.5x tier.
	require.InDelta(t, 0.233, *result, 1e-12)
}

func TestTryModelFilePricing_AppliesServiceTierPricing(t *testing.T) {
	bs := newTestBillingServiceWithPrices(map[string]*ModelPricing{
		"gpt-5.6-sol": {
			InputPricePerToken:                 0.001,
			InputPricePerTokenPriority:         0.002,
			OutputPricePerToken:                0.002,
			OutputPricePerTokenPriority:        0.004,
			CacheCreationPricePerToken:         0.003,
			CacheCreationPricePerTokenPriority: 0.006,
			CacheReadPricePerToken:             0.0005,
			CacheReadPricePerTokenPriority:     0.001,
		},
	})
	tokens := UsageTokens{
		InputTokens:         100,
		OutputTokens:        50,
		CacheCreationTokens: 20,
		CacheReadTokens:     10,
	}

	tests := []struct {
		name        string
		serviceTier string
		want        float64
	}{
		{name: "standard", serviceTier: "", want: 0.265},
		{name: "priority", serviceTier: "priority", want: 0.53},
		{name: "flex", serviceTier: "flex", want: 0.1325},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := tryModelFilePricing(bs, "gpt-5.6-sol", tokens, tt.serviceTier, time.Time{}, true)
			require.NotNil(t, result)
			require.InDelta(t, tt.want, *result, 1e-12)
		})
	}
}

func TestTryModelFilePricing_CombinesPriorityAndLongContextPricing(t *testing.T) {
	bs := newTestBillingServiceWithPrices(map[string]*ModelPricing{
		"gpt-5.6-sol": {
			InputPricePerToken:                 0.001,
			InputPricePerTokenPriority:         0.002,
			OutputPricePerToken:                0.002,
			OutputPricePerTokenPriority:        0.004,
			CacheCreationPricePerToken:         0.003,
			CacheCreationPricePerTokenPriority: 0.006,
			CacheReadPricePerToken:             0.0005,
			CacheReadPricePerTokenPriority:     0.001,
			LongContextInputThreshold:          100,
			LongContextInputMultiplier:         2,
			LongContextOutputMultiplier:        1.5,
		},
	})
	tokens := UsageTokens{
		InputTokens:         101,
		OutputTokens:        10,
		CacheCreationTokens: 5,
		CacheReadTokens:     5,
	}

	result := tryModelFilePricing(bs, "gpt-5.6-sol", tokens, "priority", time.Time{}, true)

	require.NotNil(t, result)
	// priority 单价先应用，再叠加长上下文输入 2x、输出 1.5x。
	require.InDelta(t, 0.534, *result, 1e-12)
}

func TestTryModelFilePricing_PricingNotFound(t *testing.T) {
	// "nonexistent-model" does not match any fallback pattern
	bs := newTestBillingServiceWithPrices(map[string]*ModelPricing{})
	tokens := UsageTokens{InputTokens: 100, OutputTokens: 50}
	result := tryModelFilePricing(bs, "nonexistent-model", tokens, "", time.Time{}, true)
	require.Nil(t, result)
}

func TestTryModelFilePricing_NilFallback(t *testing.T) {
	// getFallbackPricing returns nil when key maps to nil
	bs := newTestBillingServiceWithPrices(map[string]*ModelPricing{
		"claude-sonnet-4": nil,
	})
	tokens := UsageTokens{InputTokens: 100}
	result := tryModelFilePricing(bs, "claude-sonnet-4", tokens, "", time.Time{}, true)
	require.Nil(t, result)
}

func TestTryModelFilePricing_ZeroCost(t *testing.T) {
	bs := newTestBillingServiceWithPrices(map[string]*ModelPricing{
		"claude-sonnet-4": {
			InputPricePerToken:  0.001,
			OutputPricePerToken: 0.002,
		},
	})
	tokens := UsageTokens{} // all zero tokens → cost = 0 → nil
	result := tryModelFilePricing(bs, "claude-sonnet-4", tokens, "", time.Time{}, true)
	require.Nil(t, result)
}

func TestTryModelFilePricing_WithImageOutput(t *testing.T) {
	bs := newTestBillingServiceWithPrices(map[string]*ModelPricing{
		"claude-sonnet-4": {
			InputPricePerToken:       0.001,
			OutputPricePerToken:      0.002,
			ImageOutputPricePerToken: 0.01,
		},
	})
	tokens := UsageTokens{
		InputTokens:       100,
		OutputTokens:      50,
		ImageOutputTokens: 10,
	}
	result := tryModelFilePricing(bs, "claude-sonnet-4", tokens, "", time.Time{}, true)
	require.NotNil(t, result)
	// ImageOutputTokens 是 OutputTokens 的子集，先扣除再按图片单价计。
	// 100*0.001 + (50-10)*0.002 + 10*0.01 = 0.1 + 0.08 + 0.1 = 0.28
	require.InDelta(t, 0.28, *result, 1e-12)
}

func TestTryModelFilePricing_WithCacheTokens(t *testing.T) {
	bs := newTestBillingServiceWithPrices(map[string]*ModelPricing{
		"claude-sonnet-4": {
			InputPricePerToken:         0.001,
			OutputPricePerToken:        0.002,
			CacheCreationPricePerToken: 0.003,
			CacheReadPricePerToken:     0.0005,
		},
	})
	tokens := UsageTokens{
		InputTokens:         100,
		OutputTokens:        50,
		CacheCreationTokens: 200,
		CacheReadTokens:     300,
	}
	result := tryModelFilePricing(bs, "claude-sonnet-4", tokens, "", time.Time{}, true)
	require.NotNil(t, result)
	// 100*0.001 + 50*0.002 + 200*0.003 + 300*0.0005
	// = 0.1 + 0.1 + 0.6 + 0.15 = 0.95
	require.InDelta(t, 0.95, *result, 1e-12)
}

func TestTryModelFilePricing_DeepSeekPeakPricing(t *testing.T) {
	weekday := func(hour, minute int) time.Time {
		return time.Date(2026, time.August, 24, hour, minute, 0, 0, time.UTC)
	}
	for _, model := range []struct {
		name                          string
		input, output, cacheReadPrice float64
	}{
		{"deepseek-v4-flash", 1.5e-7, 6e-7, 3e-9},
		{"deepseek-v4-pro", 6.6e-7, 1.98e-6, 2.2e-8},
	} {
		for _, usage := range []struct {
			name   string
			tokens UsageTokens
		}{
			{"input", UsageTokens{InputTokens: 1000}},
			{"output", UsageTokens{OutputTokens: 500}},
			{"cache_read", UsageTokens{CacheReadTokens: 1000}},
			{"mixed", UsageTokens{InputTokens: 1000, OutputTokens: 500, CacheReadTokens: 1000}},
		} {
			t.Run(model.name+"/"+usage.name, func(t *testing.T) {
				bs := newTestBillingService()
				tokens := usage.tokens
				baseCost := float64(tokens.InputTokens)*model.input +
					float64(tokens.OutputTokens)*model.output + float64(tokens.CacheReadTokens)*model.cacheReadPrice
				for _, slot := range []struct {
					name       string
					at         time.Time
					multiplier float64
				}{
					{"before_morning_peak", weekday(0, 59), 1},
					{"morning_peak_start", weekday(1, 0), 2},
					{"morning_peak_last_minute", weekday(3, 59), 2},
					{"morning_peak_end", weekday(4, 0), 1},
					{"afternoon_peak_start", weekday(6, 0), 2},
					{"afternoon_peak_last_minute", weekday(9, 59), 2},
					{"afternoon_peak_end", weekday(10, 0), 1},
					{"saturday", time.Date(2026, time.August, 22, 2, 0, 0, 0, time.UTC), 1},
					{"sunday", time.Date(2026, time.August, 23, 7, 0, 0, 0, time.UTC), 1},
				} {
					t.Run(slot.name, func(t *testing.T) {
						cost := tryModelFilePricing(bs, model.name, tokens, "", slot.at, true)
						require.NotNil(t, cost)
						require.InDelta(t, baseCost*slot.multiplier, *cost, 1e-12)
					})
				}
			})
		}
	}
}

func TestResolveAccountStatsCost_FallsBackToLiteLLM(t *testing.T) {

	bs := newTestBillingServiceWithPrices(map[string]*ModelPricing{
		"claude-sonnet-4": {
			InputPricePerToken:  0.001,
			OutputPricePerToken: 0.002,
		},
	})

	tokens := UsageTokens{InputTokens: 100, OutputTokens: 50}

	result := resolveAccountStatsCost(
		context.Background(),
		bs,
		1, 10, "claude-sonnet-4",
		tokens, 1, 999.0, "", time.Time{}, true, 1, // totalCost ignored
	)
	require.NotNil(t, result)
	// 100*0.001 + 50*0.002 = 0.1 + 0.1 = 0.2
	require.InDelta(t, 0.2, *result, 1e-12)
}

// Scenario: 上游端点价格倍数只放大模型定价文件档，渠道计费档保持原值。
func TestResolveAccountStatsCost_UpstreamPriceFactorScalesModelFilePricingOnly(t *testing.T) {
	bs := newTestBillingServiceWithPrices(map[string]*ModelPricing{
		"claude-sonnet-4": {InputPricePerToken: 0.001, OutputPricePerToken: 0.002},
	})
	tokens := UsageTokens{InputTokens: 100, OutputTokens: 50}

	result := resolveAccountStatsCost(context.Background(), bs, 1, 10, "claude-sonnet-4", tokens, 1, 999.0, "", time.Time{}, true, 1.1)
	require.NotNil(t, result)
	require.InDelta(t, 0.22, *result, 1e-12)

}

func TestResolveAccountStatsCost_FallbackHonorsAnthropicFast(t *testing.T) {
	bs := newTestBillingServiceWithPrices(map[string]*ModelPricing{
		"claude-opus-5": {
			InputPricePerToken:  5e-6,
			OutputPricePerToken: 25e-6,
		},
	})

	result := resolveAccountStatsCost(
		context.Background(), bs,
		1, 10, "claude-opus-5",
		UsageTokens{InputTokens: 1_000_000, OutputTokens: 1_000_000},
		1, 0, "fast", time.Time{}, true, 1,
	)
	require.NotNil(t, result)
	require.InDelta(t, 60, *result, 1e-12)
}

func TestResolveAccountStatsCost_Gemini36FlashTierUsesFallbackPricing(t *testing.T) {
	bs := NewBillingService(&config.Config{}, nil)

	result := resolveAccountStatsCost(
		context.Background(),
		bs,
		1, 10, "gemini-3.6-flash-low",
		UsageTokens{InputTokens: 1_000_000, OutputTokens: 1_000_000, CacheReadTokens: 1_000_000}, 1, 0, "", time.Time{}, true, 1,
	)
	require.NotNil(t, result)
	require.InDelta(t, 4.575, *result, 1e-12)
}

func TestResolveAccountStatsCost_AllMiss_ReturnsNil(t *testing.T) {

	// BillingService with no pricing for the model
	bs := newTestBillingServiceWithPrices(map[string]*ModelPricing{})

	tokens := UsageTokens{InputTokens: 100, OutputTokens: 50}

	result := resolveAccountStatsCost(
		context.Background(),
		bs,
		1, 10, "totally-unknown-model",
		tokens, 1, 0.0, "", time.Time{}, true, 1,
	)
	require.Nil(t, result)
}

func TestResolveAccountStatsCost_NilBillingService_SkipsLiteLLM(t *testing.T) {

	result := resolveAccountStatsCost(
		context.Background(),
		nil, // billingService is nil
		1, 10, "claude-sonnet-4",
		UsageTokens{InputTokens: 100}, 1, 0.0, "", time.Time{}, true, 1,
	)
	require.Nil(t, result)
}

func TestApplyAccountStatsCost_UsesUsageLogServiceTier(t *testing.T) {
	bs := newTestBillingServiceWithPrices(map[string]*ModelPricing{
		"gpt-5.6-sol": {
			InputPricePerToken:          0.001,
			InputPricePerTokenPriority:  0.002,
			OutputPricePerToken:         0.002,
			OutputPricePerTokenPriority: 0.004,
		},
	})
	serviceTier := "priority"
	usageLog := &UsageLog{ServiceTier: &serviceTier}

	applyAccountStatsCost(
		context.Background(), usageLog, bs,
		1, 10, "gpt-5.6-sol", "gpt-5.6-sol",
		UsageTokens{InputTokens: 100, OutputTokens: 50}, 999, time.Time{}, true, 1,
	)

	require.NotNil(t, usageLog.AccountStatsCost)
	require.InDelta(t, 0.4, *usageLog.AccountStatsCost, 1e-12)
}

func TestApplyAccountStatsCost_LongContextFollowsAccountGate(t *testing.T) {
	bs := newTestBillingServiceWithPrices(map[string]*ModelPricing{
		"gpt-5.6-sol": {
			InputPricePerToken:             0.001,
			InputPricePerTokenPriority:     0.002,
			OutputPricePerToken:            0.002,
			OutputPricePerTokenPriority:    0.004,
			CacheReadPricePerToken:         0.0001,
			CacheReadPricePerTokenPriority: 0.0002,
			LongContextInputThreshold:      100,
			LongContextInputMultiplier:     2,
			LongContextOutputMultiplier:    1.5,
		},
	})
	tokens := UsageTokens{InputTokens: 101, OutputTokens: 10, CacheReadTokens: 5}
	accountOff, accountOn := false, true
	for _, tt := range []struct {
		name     string
		gate     *bool
		tier     string
		wantCost float64
	}{
		{name: "account_off", gate: &accountOff, wantCost: 0.1215},
		{name: "account_off_priority", gate: &accountOff, tier: "priority", wantCost: 0.243},
		{name: "account_on_priority", gate: &accountOn, tier: "priority", wantCost: 0.466},
		// 非 OpenAI 平台没有账号开关，按官方阶梯计。
		{name: "no_gate", wantCost: 0.233},
		{name: "no_gate_priority", tier: "priority", wantCost: 0.466},
	} {
		t.Run(tt.name, func(t *testing.T) {
			usageLog := &UsageLog{ServiceTier: &tt.tier}
			applyAccountStatsCost(context.Background(), usageLog, bs,
				1, 10, "gpt-5.6-sol", "gpt-5.6-sol", tokens, 999, time.Time{},
				accountStatsLongContextPricingEnabled(tt.gate), 1)
			require.NotNil(t, usageLog.AccountStatsCost)
			require.InDelta(t, tt.wantCost, *usageLog.AccountStatsCost, 1e-12)
		})
	}
}

// 分组开关只决定客户售价；账号统计成本按账号开关判断上游是否收取长上下文费率。
func TestOpenAIGatewayServiceRecordUsage_AccountStatsLongContextFollowsAccountGate(t *testing.T) {
	baseCost := 300000*2.5e-6 + 2000*15e-6
	longContextCost := 300000*2.5e-6*2 + 2000*15e-6*1.5
	for _, tt := range []struct {
		name             string
		groupLongContext bool
		accountExtra     map[string]any
		wantTotalCost    float64
		wantAccountCost  float64
	}{
		{name: "group_on_account_off", groupLongContext: true, wantTotalCost: longContextCost, wantAccountCost: baseCost},
		{name: "group_off_account_off", wantTotalCost: baseCost, wantAccountCost: baseCost},
		{
			name:            "group_off_account_on",
			accountExtra:    map[string]any{"openai_long_context_billing_enabled": true},
			wantTotalCost:   longContextCost,
			wantAccountCost: longContextCost,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			usageRepo := &openAIRecordUsageLogRepoStub{inserted: true}
			svc := newOpenAIRecordUsageServiceForTest(usageRepo, &openAIRecordUsageUserRepoStub{}, &openAIRecordUsageSubRepoStub{}, nil)
			swapInOpenAILadderCatalog(t, svc)
			apiKey := openAIRecordUsageAPIKeyWithGroup(svc, 1015, tt.groupLongContext)
			apiKey.GroupID = i64p(1)

			err := svc.RecordUsage(context.Background(), &OpenAIRecordUsageInput{
				Result: &OpenAIForwardResult{
					RequestID: "resp_account_stats_long_context_" + tt.name,
					Usage:     OpenAIUsage{InputTokens: 300000, OutputTokens: 2000},
					Model:     "gpt-5.4-2026-03-05",
					Duration:  time.Second,
				},
				APIKey:  apiKey,
				User:    &User{ID: 2015},
				Account: &Account{ID: 3015, Platform: PlatformOpenAI, Extra: tt.accountExtra},
			})

			require.NoError(t, err)
			require.NotNil(t, usageRepo.lastLog)
			require.InDelta(t, tt.wantTotalCost, usageRepo.lastLog.TotalCost, 1e-10)
			require.NotNil(t, usageRepo.lastLog.AccountStatsCost)
			require.InDelta(t, tt.wantAccountCost, *usageRepo.lastLog.AccountStatsCost, 1e-10)
		})
	}
}
