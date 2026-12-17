package service

import "context"

// composite 账号池 per-attempt 渠道策略薄包装。
type compositePoolDeniedPlatformsKey struct{}

// WithCompositePoolDeniedPlatforms 在 ctx 上写入 deniedPlatforms 副本（去重升序）。
// 空列表不改写 ctx。请求局部、不落任何持久状态。
func WithCompositePoolDeniedPlatforms(ctx context.Context, platforms []string) context.Context {
	normalized := normalizeCompositeCandidatePlatforms(platforms)
	if ctx == nil || len(normalized) == 0 {
		return ctx
	}
	return context.WithValue(ctx, compositePoolDeniedPlatformsKey{}, normalized)
}

// CompositePoolDeniedPlatformsFromContext 返回当前请求的 deniedPlatforms 快照
// （副本）；未携带时返回 nil。导出供 handler 断言与诊断。
func CompositePoolDeniedPlatformsFromContext(ctx context.Context) []string {
	if ctx == nil {
		return nil
	}
	platforms, ok := ctx.Value(compositePoolDeniedPlatformsKey{}).([]string)
	if !ok {
		return nil
	}
	out := make([]string, len(platforms))
	copy(out, platforms)
	return out
}

// compositePoolPlatformDenied 报告平台是否被本次请求的策略 deny 暂时排除。
func compositePoolPlatformDenied(ctx context.Context, platform string) bool {
	if ctx == nil || platform == "" {
		return false
	}
	for _, denied := range CompositePoolDeniedPlatformsFromContext(ctx) {
		if denied == platform {
			return true
		}
	}
	return false
}
