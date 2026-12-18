package service

import (
	"context"
	"errors"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"log/slog"
	"strings"
	"time"
)

type LiteRenewal struct {
	ID, AccountID int64
	Attempt       int
	Renew         bool
}
type liteRenewalStore interface {
	ClaimRenewal(context.Context) (LiteRenewal, error)
	FinishRenewal(context.Context, LiteRenewal, string, string) error
	CaptureWeek(context.Context) error
}

var errLiteIdentity = errors.New("授权身份与原账号不符")

// A re-authorization may change the token, never the verified account.
func SameLiteIdentity(a *Account, credentials map[string]any) bool {
	if a == nil || !a.IsOpenAIOAuth() {
		return true
	}
	next, _ := credentials["chatgpt_account_id"].(string)
	email, _ := credentials["email"].(string)
	oldEmail := a.GetCredential("email")
	if oldEmail == "" {
		oldEmail, _ = a.Extra["email_address"].(string)
	}
	if id := a.GetChatGPTAccountID(); id != "" {
		return id == next && (email == "" || oldEmail == "" || strings.EqualFold(email, oldEmail))
	}
	return oldEmail == "" || strings.EqualFold(email, oldEmail)
}

type liteForcedRenewal struct {
	OAuthRefreshExecutor
	rejected string
}

func (r liteForcedRenewal) NeedsRefresh(a *Account, _ time.Duration) bool {
	return a.GetOpenAIAccessToken() == r.rejected && a.Status == StatusError && strings.HasPrefix(a.ErrorMessage, "HTTP 401") && a.GetOpenAIRefreshToken() != ""
}
func (r liteForcedRenewal) Refresh(ctx context.Context, a *Account) (map[string]any, error) {
	cred, err := r.OAuthRefreshExecutor.Refresh(ctx, a)
	if err == nil && !SameLiteIdentity(a, cred) {
		return nil, errLiteIdentity
	}
	return cred, err
}
func (s *AccountUsageService) runRenewals(ctx context.Context) {
	r, ok := s.accountRepo.(liteRenewalStore)
	if !ok || s.openAIQuotaService == nil {
		return
	}
	timer := time.NewTimer(0)
	defer timer.Stop()
	var nextCapture time.Time
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
		if time.Now().After(nextCapture) {
			if err := r.CaptureWeek(ctx); err != nil && ctx.Err() == nil {
				slog.Warn("week observation deferred")
				RecordLiteActivity(r, LiteActivity{Scope: "analysis", Step: "week_capture", Outcome: "failed", Reason: "storage"})
			}
			nextCapture = time.Now().Add(10 * time.Minute)
		}
		job, err := r.ClaimRenewal(ctx)
		if err != nil || job.ID == 0 {
			if err != nil && ctx.Err() == nil {
				RecordLiteActivity(r, LiteActivity{Scope: "authorization", Step: "claim_job", Outcome: "failed", Reason: "storage"})
			}
			timer.Reset(15 * time.Second)
			continue
		}
		state, reason := s.handleRenewal(ctx, job)
		if ctx.Err() != nil {
			return
		}
		if err := r.FinishRenewal(ctx, job, state, reason); err != nil {
			slog.Warn("renewal outcome deferred", "job", job.ID)
			RecordLiteActivity(r, LiteActivity{Scope: "authorization", Step: "save_job", AccountID: job.AccountID, JobID: job.ID, Outcome: "failed", Reason: "storage", Info: LiteActivityInfo{Attempt: job.Attempt}})
		}
		timer.Reset(time.Second)
	}
}
func (s *AccountUsageService) handleRenewal(parent context.Context, j LiteRenewal) (string, string) {
	ctx, cancel := context.WithTimeout(parent, 75*time.Second)
	defer cancel()
	a, err := s.accountRepo.GetByID(ctx, j.AccountID)
	if err != nil || a == nil {
		return "failed", "unconfirmed"
	}
	if !a.IsOpenAIOAuth() || a.IsShadow() || a.IsSyntheticUITest() {
		return "skipped", "unconfirmed"
	}
	if j.Renew && a.Status == StatusError && strings.HasPrefix(a.ErrorMessage, "HTTP 401") {
		p := s.openAIQuotaService.tokenProvider
		if a.GetOpenAIRefreshToken() == "" || p == nil || p.refreshAPI == nil || p.executor == nil || a.IsOpenAIPersonalAccessToken() {
			return "waiting", "authorization"
		}
		res, e := p.refreshAPI.RefreshIfNeeded(ctx, a, liteForcedRenewal{p.executor, a.GetOpenAIAccessToken()}, 0)
		if errors.Is(e, errLiteIdentity) {
			return "waiting", "identity"
		}
		if e != nil || res == nil || res.LockHeld || res.Account == nil {
			if ctx.Err() != nil || res != nil && res.LockHeld {
				return "failed", "network"
			}
			return "waiting", "authorization"
		}
		a = res.Account
	}
	updates, err := s.refreshOpenAIWindows(ctx, a)
	if err != nil && infraerrors.Code(err) == 401 {
		return "waiting", "authorization"
	}
	if err != nil || !hasOpenAIQuotaObservation(updates) {
		return "failed", "unconfirmed"
	}
	current, err := s.accountRepo.GetByID(ctx, a.ID)
	if err != nil || current == nil || current.Status != StatusActive || current.GetOpenAIAccessToken() != a.GetOpenAIAccessToken() {
		return "failed", "unconfirmed"
	}
	return "done", "verified"
}
