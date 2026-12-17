package service

import "testing"

func TestNormalizeGroupPlatformDefaultsToOpenAI(t *testing.T) {
	if got := NormalizeGroupPlatform(""); got != PlatformOpenAI {
		t.Fatalf("空 platform 应归一化为 %s，got %s", PlatformOpenAI, got)
	}
	if got := NormalizeGroupPlatform(PlatformAnthropic); got != PlatformAnthropic {
		t.Fatalf("显式 platform 不应被改写，got %s", got)
	}
	// 归一化后的默认平台必须真的支持利润控制，否则预校验仍会误拒。
	if err := ValidateProfitControlConfig(NormalizeGroupPlatform(""), true, 0.3, 0.05); err != nil {
		t.Fatalf("省略 platform 且启用利润控制不应被预校验拒绝: %v", err)
	}
}
