package service

import (
	"context"
	"time"
)

// reasoningEffort 是最终转发等级；按账号统计定价中配置的等级倍率计费。
func resolveAccountStatsCost(
	ctx context.Context,
	billingService *BillingService,
	accountID int64,
	groupID int64,
	upstreamModel string,
	tokens UsageTokens,
	requestCount int,
	totalCost float64,
	serviceTier string,
	pricingAt time.Time,
	longContextPricingEnabled bool,
	upstreamPriceFactor float64,
	reasoningEfforts ...string,
) *float64 {
	reasoningEffort := ""
	if len(reasoningEfforts) > 0 {
		reasoningEffort = reasoningEfforts[0]
	}
	if upstreamModel == "" {
		return nil
	}
	// 优先级 3：模型定价文件（LiteLLM）默认价格
	if billingService != nil {
		cost := tryModelFilePricing(billingService, upstreamModel, tokens, serviceTier, pricingAt, longContextPricingEnabled, reasoningEffort)
		if cost != nil && upstreamPriceFactor > 0 {
			*cost *= upstreamPriceFactor
		}
		return cost
	}

	return nil
}

// tryModelFilePricing 使用模型定价文件（LiteLLM/fallback）中的价格计算费用。
// 与用户计费共用同一条定价管线，避免这里维护第二份"单价 × token 数"实现后，
// 每加一个定价特性都要手工镜像一次。解析器不配置渠道或分组，保持优先级 3 的
// 语义：只取模型定价文件，不引入自定义售价。
func tryModelFilePricing(billingService *BillingService, model string, tokens UsageTokens, serviceTier string, pricingAt time.Time, longContextPricingEnabled bool, reasoningEfforts ...string) *float64 {
	reasoningEffort := ""
	if len(reasoningEfforts) > 0 {
		reasoningEffort = reasoningEfforts[0]
	}
	resolver := NewModelPricingResolver(billingService)
	resolved := resolver.Resolve(context.Background(), PricingInput{Model: model})
	// 无分组的解析结果默认开启长上下文，CostInput.LongContextBillingEnabled=false 无法否决，
	// 因此直接覆写解析结果。
	resolved.longContextPricingEnabled = longContextPricingEnabled
	breakdown, err := billingService.CalculateCostUnified(CostInput{
		Ctx:             context.Background(),
		Model:           model,
		Tokens:          tokens,
		RateMultiplier:  1,
		ServiceTier:     normalizeBillingServiceTier(serviceTier),
		ReasoningEffort: reasoningEffort,
		PricingAt:       pricingAt,
		Resolver:        resolver,
		Resolved:        resolved,
	})
	if err != nil || breakdown == nil || breakdown.TotalCost <= 0 {
		return nil
	}
	return &breakdown.TotalCost
}
func applyAccountStatsCost(
	ctx context.Context,
	usageLog *UsageLog,
	bs *BillingService,
	accountID int64, groupID int64,
	upstreamModel, requestedModel string,
	tokens UsageTokens,
	totalCost float64,
	pricingAt time.Time,
	longContextPricingEnabled bool,
	upstreamPriceFactor float64,
) {
	model := upstreamModel
	if model == "" {
		model = requestedModel
	}
	requestCount := 1
	if usageLog != nil && usageLog.ImageCount > 0 {
		requestCount = usageLog.ImageCount
	}
	serviceTier := ""
	reasoningEffort := ""
	if usageLog != nil && usageLog.ServiceTier != nil {
		serviceTier = *usageLog.ServiceTier
	}
	if usageLog != nil && usageLog.ReasoningEffort != nil {
		reasoningEffort = *usageLog.ReasoningEffort
	}
	usageLog.AccountStatsCost = resolveAccountStatsCost(
		ctx, bs, accountID, groupID, model, tokens, requestCount, totalCost, serviceTier, pricingAt, longContextPricingEnabled, upstreamPriceFactor, reasoningEffort,
	)
}

// applyAccountStatsCostWithTurns evaluates account stats cost per turn when a
// single downstream request executed multiple internal turns (such as server-side
// video_read), preventing aggregate token counts from crossing long-context tiers
func applyAccountStatsCostWithTurns(
	ctx context.Context,
	usageLog *UsageLog,
	bs *BillingService,
	accountID int64, groupID int64,
	upstreamModel, requestedModel string,
	tokens UsageTokens,
	turnUsages []OpenAIUsage,
	totalCost float64,
	pricingAt time.Time,
	longContextPricingEnabled bool,
	upstreamPriceFactor float64,
) {
	if len(turnUsages) == 0 {
		applyAccountStatsCost(
			ctx, usageLog, bs, accountID, groupID, upstreamModel, requestedModel,
			tokens, totalCost, pricingAt, longContextPricingEnabled, upstreamPriceFactor,
		)
		return
	}
	model := upstreamModel
	if model == "" {
		model = requestedModel
	}
	if model == "" {
		return
	}
	serviceTier := ""
	reasoningEffort := ""
	if usageLog != nil && usageLog.ServiceTier != nil {
		serviceTier = *usageLog.ServiceTier
	}
	if usageLog != nil && usageLog.ReasoningEffort != nil {
		reasoningEffort = *usageLog.ReasoningEffort
	}
	if bs != nil {
		var sum float64
		var anyPositive bool
		for _, turn := range turnUsages {
			turnTier := serviceTier
			if turn.HasBillingServiceTier {
				turnTier = turn.BillingServiceTier
			}
			if c := tryModelFilePricing(bs, model, turn.billingUsageTokens(), turnTier, pricingAt, longContextPricingEnabled, reasoningEffort); c != nil {
				if upstreamPriceFactor > 0 {
					*c *= upstreamPriceFactor
				}
				sum += *c
				anyPositive = true
			}
		}
		if anyPositive && sum > 0 {
			usageLog.AccountStatsCost = &sum
		}
	}
}

// accountStatsLongContextPricingEnabled 判断账号统计成本是否计入长上下文阶梯。
// 账号统计成本反映上游实际成本：OpenAI 账号由开关声明上游是否收取长上下文费率；
// 其它平台没有该开关（accountGate 为 nil），按官方阶梯计。分组开关只决定客户售价，
// 不参与成本判断。
func accountStatsLongContextPricingEnabled(accountGate *bool) bool {
	return accountGate == nil || *accountGate
}
