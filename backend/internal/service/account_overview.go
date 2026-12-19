package service

import (
	"context"
	"encoding/json"
	"math"
	"time"
)

const UpstreamDeletedMessage = "上游账号已封禁"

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

type AccountAutomationSettings struct {
	PauseOnDegraded    bool `json:"pause_on_degraded"`
	AutoReloginEnabled bool `json:"auto_relogin_enabled"`
}

type AudioResult struct {
	DurationMS      int64     `json:"-"`
	CheckedAt       time.Time `json:"checked_at"`
	Verdict         string    `json:"verdict"`
	Reason          string    `json:"reason"`
	HTTPStatus      int       `json:"http_status,omitempty"`
	Automatic       bool      `json:"automatic"`
	Model           string    `json:"model,omitempty"`
	Version         int       `json:"version,omitempty"`
	IntervalMinutes int       `json:"interval_minutes,omitempty"`
}

type AccountOverview struct {
	five, seven     *UsageProgress
	restrictedUntil *time.Time
	Verification    json.RawMessage `json:"verification,omitempty"`
	Deletion        json.RawMessage `json:"deletion,omitempty"`
	Category        string          `json:"category"`
	FiveFull        bool            `json:"five_full"`
	SevenFull       bool            `json:"seven_full"`
	Schedulable     bool            `json:"schedulable"`
	Refreshable     bool            `json:"refreshable"`
	QuotaError      string          `json:"quota_error,omitempty"`
	QuotaUpdated    string          `json:"quota_updated,omitempty"`
	Testable        bool            `json:"testable"`
	Audio           *AudioResult    `json:"audio,omitempty"`
	DisabledAt      *time.Time      `json:"disabled_at,omitempty"`
	DisableReason   string          `json:"disable_reason,omitempty"`
}

func IsOverviewCategory(status string) bool {
	switch status {
	case "available", "paused", AudioDegraded, "restricted", "abnormal", "verification", "deleted", "unconfirmed", "exhausted_5h", "exhausted_7d":
		return true
	}
	return false
}

// A retest updates the last verdict, but only resuming scheduling clears the
// pause reason. Keep authentication errors and confirmed access issues visible.
func (o *AccountOverview) SetDisableInfo(at *time.Time, reason string) {
	o.DisabledAt, o.DisableReason = at, reason
	if o.Category == "paused" && !o.Schedulable && reason == AudioDegraded {
		o.Category = AudioDegraded
	}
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
	o := AccountOverview{Schedulable: a.Schedulable, Refreshable: a.IsOpenAIOAuth() && !a.IsShadow() && !a.IsSyntheticUITest()}
	o.QuotaUpdated, _ = a.Extra["codex_usage_updated_at"].(string)
	window := func(label string) *UsageProgress {
		n, ok := resolveAccountExtraNumber(a.Extra, "codex_"+label+"_used_percent")
		if !ok || n < 0 || math.IsNaN(n) || math.IsInf(n, 0) {
			return nil
		}
		return buildCodexUsageProgressFromExtra(a.Extra, label, now)
	}
	known := true
	if a.IsOpenAIOAuthLike() {
		o.five, o.seven = window("5h"), window("7d")
		o.FiveFull = o.five != nil && o.five.Utilization >= 100
		o.SevenFull = o.seven != nil && o.seven.Utilization >= 100
		known = o.five != nil && o.seven != nil
	}
	future := func(at *time.Time) bool { return at != nil && at.After(now) }
	for _, at := range []*time.Time{a.RateLimitResetAt, a.OverloadUntil, a.TempUnschedulableUntil} {
		if future(at) && (o.restrictedUntil == nil || at.After(*o.restrictedUntil)) {
			o.restrictedUntil = at
		}
	}
	limited := o.restrictedUntil != nil ||
		(a.ExpiresAt != nil && !a.ExpiresAt.After(now)) || o.FiveFull || o.SevenFull ||
		(a.SupportsAccountQuota() && a.IsQuotaExceeded())
	switch {
	case a.Status == StatusError:
		o.Category = "abnormal"
	case !a.IsActive() || !a.Schedulable:
		o.Category = "paused"
	// Window filters match both flags independently. Keep exhausted accounts
	// out of the catch-all for other scheduling restrictions.
	case o.FiveFull:
		o.Category = "exhausted_5h"
	case o.SevenFull:
		o.Category = "exhausted_7d"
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

// Sort using the same reset-aware windows that determine the card and category.
// Missing readings stay after measured ones in either direction.
func (o AccountOverview) SortValue(key string, now time.Time) (float64, bool) {
	switch key {
	case "remaining_5h", "remaining_7d", "reset_5h", "reset_7d":
		w := o.five
		if key == "remaining_7d" || key == "reset_7d" {
			w = o.seven
		}
		if w != nil {
			if key == "remaining_5h" || key == "remaining_7d" {
				return math.Max(0, 100-w.Utilization), true
			}
			if w.ResetsAt != nil && w.ResetsAt.After(now) {
				return float64(w.ResetsAt.UnixMilli()), true
			}
		}
	case "restriction_reset":
		if at := o.restrictedUntil; at != nil && at.After(now) {
			return float64(at.UnixMilli()), true
		}
	case "access_confirmed_at":
		snapshot := o.Verification
		if len(snapshot) == 0 {
			snapshot = o.Deletion
		}
		var issue struct {
			At time.Time `json:"confirmed_at"`
		}
		if len(snapshot) > 0 && json.Unmarshal(snapshot, &issue) == nil && !issue.At.IsZero() {
			return float64(issue.At.UnixMilli()), true
		}
	case "audio_checked_at":
		if o.Audio != nil && !o.Audio.CheckedAt.IsZero() {
			return float64(o.Audio.CheckedAt.UnixMilli()), true
		}
	case "disabled_at":
		if o.DisabledAt != nil {
			return float64(o.DisabledAt.UnixMilli()), true
		}
	case "quota_updated":
		if at, err := parseTime(o.QuotaUpdated); err == nil && !at.IsZero() {
			return float64(at.UnixMilli()), true
		}
	}
	return 0, false
}

type AudioScan struct {
	At              time.Time
	Revision        int64
	IntervalMinutes int
	IDs             []int64
	Candidates      []int64
}

type AccountAudioRepository interface {
	TrainingSettings(context.Context) (TrainingSettings, error)
	SetTrainingSettings(context.Context, bool) (TrainingSettings, error)
	AutomationSettings(context.Context) (AccountAutomationSettings, error)
	SetAutomationSettings(context.Context, AccountAutomationSettings) (AccountAutomationSettings, error)
	AudioSettings(context.Context) (AudioSettings, error)
	SetAudioSettings(context.Context, bool, int) (AudioSettings, error)
	AccountOverview(context.Context, string, string, string) (map[int64]AccountOverview, error)
	ClaimAudioScan(context.Context) (AudioScan, error)
	AudioScanCurrent(context.Context, AudioScan) (bool, error)
	SaveAudioResult(context.Context, *Account, AudioResult, *AudioScan, string) (bool, error)
}
