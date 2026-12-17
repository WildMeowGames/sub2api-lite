//go:build unit

package service

import (
	"context"
	"math"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
)

func TestReasoningEffortBillingMultiplier(t *testing.T) {
	multipliers := map[string]float64{"none": 0.5, "minimal": 0.75, "low": 0.9, "medium": 1.25, "high": 1.5, "xhigh": 2, "max": 3}
	for _, tc := range []struct {
		effort string
		want   float64
	}{
		{"none", 0.5}, {"minimal", 0.75}, {"low", 0.9}, {"medium", 1.25},
		{"high", 1.5}, {"xhigh", 2}, {"max", 3}, {" Extra-High ", 2},
		{" MAX ", 3}, {"", 1}, {"unknown", 1},
	} {
		t.Run(tc.effort, func(t *testing.T) {
			require.Equal(t, tc.want, reasoningEffortBillingMultiplier(tc.effort, multipliers))
		})
	}
	require.Equal(t, 1.0, reasoningEffortBillingMultiplier("max", nil))
	for _, invalid := range []float64{0, -1, math.NaN(), math.Inf(1)} {
		require.Equal(t, 1.0, reasoningEffortBillingMultiplier("max", map[string]float64{"max": invalid}))
	}
}

func TestReasoningEffortBillingSupportsAllModelsAndLevels(t *testing.T) {
	for _, model := range []string{"claude-fable-5-1", "gpt-5.4", "gemini-2.5-pro", "custom-model"} {
		t.Run(model, func(t *testing.T) {
			bs, resolver := newTokenCostTestEnv(t, nil)
			group := &Group{ID: 100, Platform: PlatformOpenAI, ModelPricing: []GroupModelPricing{{
				Platform: PlatformOpenAI, Models: []string{model}, BillingMode: BillingModeToken,
				InputPrice: testPtrFloat64(1e-6), OutputPrice: testPtrFloat64(2e-6),
				ReasoningEffortMultipliers: map[string]float64{"none": 0.5, "high": 1.5, "max": 3},
			}}}
			for effort, multiplier := range map[string]float64{"none": 0.5, "high": 1.5, "max": 3, "low": 1, "": 1} {
				cost, err := bs.CalculateTokenCostForRequest(TokenCostRequest{
					Ctx: context.Background(), Model: model, Group: group, Resolver: resolver,
					Tokens: UsageTokens{InputTokens: 1000, OutputTokens: 200}, RateMultiplier: 0.8,
					ReasoningEffort: effort,
				})
				require.NoError(t, err)
				require.InDelta(t, 0.0014*multiplier, cost.TotalCost, 1e-12, effort)
				require.InDelta(t, cost.TotalCost*0.8, cost.ActualCost, 1e-12, effort)
			}
		})
	}
}

func TestReasoningEffortBillingGroupOverrideAndUnitBilling(t *testing.T) {
	for _, mode := range []BillingMode{BillingModeToken, BillingModePerRequest, BillingModeImage, BillingModeVideo} {
		t.Run(string(mode), func(t *testing.T) {
			bs, resolver := newTokenCostTestEnv(t, nil)
			group := &Group{ID: 100, Platform: PlatformOpenAI, ModelPricing: []GroupModelPricing{{
				Models: []string{"custom-model"}, BillingMode: mode,
				InputPrice: testPtrFloat64(1e-6), PerRequestPrice: testPtrFloat64(0.1),
				ReasoningEffortMultipliers: map[string]float64{"high": 1.25},
			}}}
			for effort, multiplier := range map[string]float64{"high": 1.25, "max": 1} {
				input := CostInput{
					Ctx: context.Background(), Model: "custom-model", Group: group, GroupID: &group.ID,
					Tokens: UsageTokens{InputTokens: 1000}, RequestCount: 2, RateMultiplier: 0.8,
					ReasoningEffort: effort, Resolver: resolver,
				}
				cost, err := bs.CalculateCostUnified(input)
				require.NoError(t, err)
				base := 0.2
				if mode == BillingModeToken {
					base = 0.001
				}
				require.InDelta(t, base*multiplier, cost.TotalCost, 1e-12)
				require.InDelta(t, cost.TotalCost*0.8, cost.ActualCost, 1e-12)
			}
		})
	}
}

func TestReasoningEffortBillingNoResolverPreservesCatalogPolicies(t *testing.T) {
	bs := NewBillingService(&config.Config{}, nil)
	tokens := UsageTokens{InputTokens: 300000, OutputTokens: 100, CacheCreationTokens: 20, CacheReadTokens: 10}
	for _, applyLongContext := range []bool{false, true} {
		for _, serviceTier := range []string{"", "priority", "flex"} {
			for _, rateMultiplier := range []float64{-1, 0, 0.8} {
				want, err := bs.calculateCostInternalWithPolicy("gpt-5.4", tokens, rateMultiplier, serviceTier, nil, applyLongContext)
				require.NoError(t, err)
				got, err := bs.CalculateCostUnified(CostInput{
					Model: "gpt-5.4", Tokens: tokens, RateMultiplier: rateMultiplier,
					ServiceTier: serviceTier, LongContextBillingEnabled: &applyLongContext, ReasoningEffort: "max",
				})
				require.NoError(t, err)
				require.Equal(t, want, got)
			}
		}
	}
}

func TestReasoningEffortBillingPreservesForwardedNoneAndMinimal(t *testing.T) {
	for _, effort := range []string{"none", "minimal"} {
		t.Run(effort, func(t *testing.T) {
			for _, body := range [][]byte{
				[]byte(`{"model":"gpt-5.4","reasoning":{"effort":"` + effort + `"}}`),
				[]byte(`{"model":"gpt-5.4","reasoning_effort":"` + effort + `"}`),
			} {
				got := extractOpenAIReasoningEffortFromBody(body, "gpt-5.4")
				require.NotNil(t, got)
				require.Equal(t, effort, *got)
				require.Equal(t, 0.5, reasoningEffortBillingMultiplier(*got, map[string]float64{effort: 0.5}))
				require.Equal(t, got, extractCCReasoningEffortFromBody(body, "gpt-5.4"))
			}
			for _, body := range []map[string]any{
				{"reasoning": map[string]any{"effort": effort}},
				{"reasoning_effort": effort},
			} {
				got := extractOpenAIReasoningEffort(body, "gpt-5.4")
				require.NotNil(t, got)
				require.Equal(t, effort, *got)
			}
			body := []byte(`{"model":"gpt-5.4","reasoning":{"effort":"` + effort + `"}}`)
			got := ExtractResponsesReasoningEffortFromBody(body, "gpt-5.4")
			require.NotNil(t, got)
			require.Equal(t, effort, *got)
		})
	}

	// A compatibility endpoint that strips none must not bill the removed request preference.
	account := &Account{Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Credentials: map[string]any{"base_url": "https://compat.example/v1"}}
	filtered, err := filterOpenAIResponsesNoneReasoningEffortForAccount(account, []byte(`{"model":"custom-model","reasoning":{"effort":"none"}}`))
	require.NoError(t, err)
	require.Nil(t, extractOpenAIReasoningEffortFromBody(filtered, "custom-model"))
}
