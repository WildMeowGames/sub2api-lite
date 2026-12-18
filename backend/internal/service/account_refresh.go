package service

import (
	"context"
	"errors"
	"log/slog"
	"time"
)

type AccountRefreshSettings struct {
	Enabled         bool `json:"enabled"`
	IntervalMinutes int  `json:"interval_minutes"`
}

type AccountRefreshRepository interface {
	RefreshSettings(context.Context) (AccountRefreshSettings, error)
	SetRefreshSettings(context.Context, AccountRefreshSettings) error
	ClaimQuotaRefresh(context.Context) (int64, time.Duration, error)
}

func (s *AccountUsageService) RefreshRepository() (AccountRefreshRepository, error) {
	if s != nil {
		if repo, ok := s.accountRepo.(AccountRefreshRepository); ok {
			return repo, nil
		}
	}
	return nil, errors.New("account refresh unavailable")
}

// The worker is independent of the browser and serializes automatic requests.
// Network failure leaves the short retry delay intact, without claiming a fresh
// observation. A real quota/auth response starts the regular per-account timer.
func (s *AccountUsageService) runQuotaRefresh(ctx context.Context) {
	repo, err := s.RefreshRepository()
	if err != nil || s.openAIQuotaService == nil {
		return
	}
	timer := time.NewTimer(0)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
		id, wait, err := repo.ClaimQuotaRefresh(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			slog.Warn("account refresh schedule failed", "error", err)
			wait = 5 * time.Second
		} else if id > 0 {
			s.refreshOneQuota(ctx, id)
			wait = 0
		}
		timer.Reset(wait)
	}
}

func (s *AccountUsageService) refreshOneQuota(parent context.Context, id int64) {
	ctx, cancel := context.WithTimeout(parent, 25*time.Second)
	defer cancel()
	a, err := s.accountRepo.GetByID(ctx, id)
	if err != nil || a == nil || !a.IsOpenAIOAuth() || a.IsShadow() || a.IsSyntheticUITest() {
		return
	}
	// The worker only reads quota. It never calls a model or consumes reset credits.
	_, err = s.refreshOpenAIWindows(ctx, a)
	if err != nil && ctx.Err() == nil {
		slog.Debug("account quota refresh failed", "account_id", id)
	}
}
