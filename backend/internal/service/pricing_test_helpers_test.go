//go:build unit

package service

func ptrFloat(f float64) *float64 { return &f }

func validTimePricingForTest() *PricingTimeRule {
	return &PricingTimeRule{Timezone: "Asia/Shanghai", Periods: []PricingTimePeriod{
		{StartTime: "09:00", EndTime: "12:00", Multiplier: 2},
	}}
}

func newStubPricingServiceFromMap(data map[string]*LiteLLMModelPricing) *PricingService {
	return &PricingService{pricingData: data}
}

func ptrInt64(i int64) *int64 { return &i }

func tokenPricingForModels(models []string, inputPerMillion float64) GroupModelPricing {
	return GroupModelPricing{
		Platform:        PlatformOpenAI,
		Models:          models,
		BillingMode:     BillingModeToken,
		InputPrice:      float64Ptr(inputPerMillion / 1e6),
		OutputPrice:     float64Ptr(2.4e-6),
		CacheWritePrice: float64Ptr(0.5e-6),
		CacheReadPrice:  float64Ptr(0.04e-6),
	}
}
