package service

import (
	"context"
	"math"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestOpenAISchedulingRateFallback(t *testing.T) {
	now := time.Now()
	for _, accountType := range []string{AccountTypeAPIKey, AccountTypeOAuth} {
		for _, configured := range []float64{0, 0.3, 1, 4, math.NaN(), math.Inf(1)} {
			account := upstreamCostTestAccount(1, "ok", 0.6, now, time.Hour)
			account.Type = accountType
			account.RateMultiplier = &configured
			rate, ok := openAISchedulingRate(account, now, nil)
			require.True(t, ok)
			require.Equal(t, 1.0, rate)
		}
	}
	oauth := upstreamCostTestOAuthAccount(1)
	oauth.RateMultiplier = floatPtr(0.3)
	for _, override := range []float64{0, 0.7} {
		rate, ok := openAISchedulingRate(oauth, now, &override)
		require.True(t, ok)
		require.Equal(t, override, rate)
	}
	for _, override := range []float64{-1, math.NaN(), math.Inf(1)} {
		rate, ok := openAISchedulingRate(oauth, now, &override)
		require.True(t, ok)
		require.Equal(t, 1.0, rate)
	}
	_, ok := openAISchedulingRate(nil, now, nil)
	require.False(t, ok)
}

func TestOpenAISchedulingRateFallbackSharedByBothModes(t *testing.T) {
	now := time.Now()
	for _, accountType := range []string{AccountTypeAPIKey, AccountTypeOAuth} {
		t.Run(accountType, func(t *testing.T) {
			cheap := &Account{ID: 1, Platform: PlatformOpenAI, Type: accountType, RateMultiplier: floatPtr(0.3)}
			expensive := &Account{ID: 2, Platform: PlatformOpenAI, Type: accountType, RateMultiplier: floatPtr(0.8)}
			accounts := []*Account{cheap, expensive}
			order := newOpenAILegacyUpstreamRateOrder(accounts, now, nil)
			require.False(t, order.enabled)
			require.Zero(t, order.compare(cheap, expensive))
			factors := openAIUpstreamCostFactors(accounts, now, nil)
			require.Equal(t, factors[cheap.ID], factors[expensive.ID])
			if accountType == AccountTypeOAuth {
				order = newOpenAILegacyUpstreamRateOrder(accounts, now, floatPtr(0.7))
				require.False(t, order.enabled)
				factors = openAIUpstreamCostFactors(accounts, now, floatPtr(0.7))
				require.Equal(t, factors[cheap.ID], factors[expensive.ID])
			}
		})
	}
}

func TestOpenAIOAuthSchedulingRateRuntimePreservesExplicitClear(t *testing.T) {
	resetOpenAIAdvancedSchedulerSettingCacheForTest()
	defer resetOpenAIAdvancedSchedulerSettingCacheForTest()
	for _, tt := range []struct {
		name   string
		values map[string]string
		want   *float64
	}{
		{"absent", map[string]string{}, floatPtr(1)},
		{"cleared", map[string]string{SettingKeyOpenAIOAuthSchedulingRateMultiplier: ""}, nil},
		{"zero", map[string]string{SettingKeyOpenAIOAuthSchedulingRateMultiplier: "0"}, floatPtr(0)},
		{"override", map[string]string{SettingKeyOpenAIOAuthSchedulingRateMultiplier: "0.7"}, floatPtr(0.7)},
	} {
		t.Run(tt.name, func(t *testing.T) {
			resetOpenAIAdvancedSchedulerSettingCacheForTest()
			svc := &OpenAIGatewayService{
				rateLimitService: &RateLimitService{settingService: &SettingService{
					settingRepo: &openAIAdvancedSchedulerSettingRepoStub{values: tt.values},
				}},
			}
			for i := 0; i < 2; i++ {
				require.Equal(t, tt.want, svc.openAIOAuthSchedulingRateMultiplier(context.Background()))
			}
		})
	}
}
