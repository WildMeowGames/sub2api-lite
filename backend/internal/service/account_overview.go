package service

import (
	"context"
	"math"
	"time"
)

const (
	AudioModel    = "gpt-6.3-astra"
	AudioHealthy  = "healthy"
	AudioDegraded = "degraded"
	AudioUnknown  = "inconclusive"
)

type AudioSettings struct {
	Enabled         bool       `json:"enabled"`
	IntervalMinutes int        `json:"interval_minutes"`
	LastScanAt      *time.Time `json:"last_scan_at,omitempty"`
}

type AudioResult struct {
	CheckedAt  time.Time `json:"checked_at"`
	Verdict    string    `json:"verdict"`
	Reason     string    `json:"reason"`
	HTTPStatus int       `json:"http_status,omitempty"`
	Automatic  bool      `json:"automatic"`
}

type AccountOverview struct {
	Category      string       `json:"category"`
	FiveFull      bool         `json:"five_full"`
	SevenFull     bool         `json:"seven_full"`
	Schedulable   bool         `json:"schedulable"`
	Testable      bool         `json:"testable"`
	Audio         *AudioResult `json:"audio,omitempty"`
	DisabledAt    *time.Time   `json:"disabled_at,omitempty"`
	DisableReason string       `json:"disable_reason,omitempty"`
}

func IsOverviewCategory(status string) bool {
	switch status {
	case "available", "paused", "restricted", "abnormal", "unconfirmed", "exhausted_5h", "exhausted_7d":
		return true
	}
	return false
}

func (o AccountOverview) Matches(category string) bool {
	switch category {
	case "":
		return true
	case "exhausted_5h":
		return o.FiveFull
	case "exhausted_7d":
		return o.SevenFull
	default:
		return o.Category == category
	}
}

// Use the same stored readings and reset rules as the card. No upstream calls.
func AccountOverviewAt(a *Account, now time.Time) AccountOverview {
	o := AccountOverview{Schedulable: a.Schedulable}
	window := func(label string) (known, full bool) {
		n, ok := resolveAccountExtraNumber(a.Extra, "codex_"+label+"_used_percent")
		if !ok || n < 0 || math.IsNaN(n) || math.IsInf(n, 0) {
			return false, false
		}
		p := buildCodexUsageProgressFromExtra(a.Extra, label, now)
		return true, p != nil && p.Utilization >= 100
	}
	known := true
	if a.IsOpenAIOAuthLike() {
		var five, seven bool
		five, o.FiveFull = window("5h")
		seven, o.SevenFull = window("7d")
		known = five && seven
	}
	future := func(at *time.Time) bool { return at != nil && at.After(now) }
	limited := future(a.RateLimitResetAt) || future(a.OverloadUntil) || future(a.TempUnschedulableUntil) ||
		(a.ExpiresAt != nil && !a.ExpiresAt.After(now)) || o.FiveFull || o.SevenFull ||
		(a.SupportsAccountQuota() && a.IsQuotaExceeded())
	switch {
	case a.Status == StatusError:
		o.Category = "abnormal"
	case !a.IsActive() || !a.Schedulable:
		o.Category = "paused"
	case limited:
		o.Category = "restricted"
	case !known:
		o.Category = "unconfirmed"
	default:
		o.Category = "available"
	}
	// A manual scheduling pause alone does not prevent a diagnostic.
	o.Testable = a.IsOpenAIOAuthLike() && a.IsActive() && !limited && !a.IsSyntheticUITest() &&
		!a.IsShadow() && !a.IsOpenAIAgentIdentity() && !a.isModelRateLimitedWithContext(context.Background(), AudioModel) && a.IsModelSupported(AudioModel) &&
		resolveOpenAIAccountUpstreamModelForRequest(a, AudioModel, false) == AudioModel
	return o
}

type AudioScan struct {
	At         time.Time
	Revision   int64
	IDs        []int64
	Candidates []int64
}

type AccountAudioRepository interface {
	AudioSettings(context.Context) (AudioSettings, error)
	SetAudioSettings(context.Context, bool, int) (AudioSettings, error)
	AccountOverview(context.Context, string, string, string) (map[int64]AccountOverview, error)
	ClaimAudioScan(context.Context) (AudioScan, error)
	AudioScanCurrent(context.Context, AudioScan) (bool, error)
	SaveAudioResult(context.Context, *Account, AudioResult, *AudioScan, string) (bool, error)
}
