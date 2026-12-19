package service

import (
	"context"
	"math"
	"sort"
	"strings"
	"time"
)

type automaticConcurrencyCandidate struct {
	*Account
	reset7d, reset5h time.Duration
}

// Read both windows once per candidate, relative to the same instant for the
// entire selection. Expired or missing windows sort after future resets.
func automaticCandidateAt(a *Account, now time.Time) automaticConcurrencyCandidate {
	delay := func(window string) time.Duration {
		if at, ok := openAICodexWindowResetAt(a.Extra, window); ok && at.After(now) {
			return at.Sub(now)
		}
		return math.MaxInt64
	}
	return automaticConcurrencyCandidate{Account: a, reset7d: delay("7d"), reset5h: delay("5h")}
}

func (c automaticConcurrencyCandidate) exhausted() bool {
	return (c.reset7d != math.MaxInt64 && readOpenAIQuotaUsedPercent(c.Extra, "7d") >= 100) ||
		(c.reset5h != math.MaxInt64 && readOpenAIQuotaUsedPercent(c.Extra, "5h") >= 100)
}

// Both scheduler variants enter here before ordinary stickiness or top-K
// sampling. An entirely fixed pool keeps its original scheduling and wait plans.
func (s *OpenAIGatewayService) selectAutomaticConcurrency(ctx context.Context, req OpenAIAccountScheduleRequest) (
	selection *AccountSelectionResult, decision OpenAIAccountScheduleDecision, handled bool, err error,
) {
	if req.Platform != PlatformOpenAI || s.concurrencyService == nil {
		return
	}
	cache, ok := s.concurrencyService.cache.(LeastBusyAccountCache)
	if !ok {
		return
	}
	start := time.Now()
	accounts, err := s.listSchedulableAccounts(ctx, req.GroupID, req.Platform)
	if err != nil {
		return nil, decision, true, err
	}
	scheduler := &defaultOpenAIAccountScheduler{service: s}
	if req.SessionHash != "" && s.cache != nil {
		req.StickyAccountID, _ = s.getStickySessionAccountID(ctx, req.GroupID, req.SessionHash)
		ctx = withOpenAIImageSizeStickyAccount(ctx, req.StickyAccountID)
	}
	req.RequirePrivacySet = s.openAIGroupRequiresPrivacySet(ctx, req.GroupID)
	candidates := make([]automaticConcurrencyCandidate, 0, len(accounts))
	var sticky *Account
	for i := range accounts {
		a := &accounts[i]
		if _, excluded := req.ExcludedIDs[a.ID]; excluded {
			continue
		}
		if !a.IsSchedulableForModelWithContext(ctx, req.RequestedModel) ||
			!openAISchedulingPlatformMatchesAccount(ctx, a, req.Platform) ||
			!scheduler.isAccountRequestCompatible(ctx, a, req) ||
			!scheduler.isAccountTransportCompatible(a, req.RequiredTransport) ||
			(req.RequireCompact && openAICompactSupportTier(a) == 0) {
			continue
		}
		handled = handled || a.AutomaticConcurrency()
		candidate := automaticCandidateAt(a, start)
		if !candidate.exhausted() {
			candidates = append(candidates, candidate)
			if a.ID == req.StickyAccountID {
				sticky = a
			}
		}
	}
	if !handled {
		return
	}
	defer func() { decision.LatencyMs = time.Since(start).Milliseconds() }()
	// A continuation which needs the original response must never be moved to
	// a less busy account. Use the normal owner checks and fixed-owner wait plan.
	if !req.PreviousResponseCanMove && strings.TrimSpace(req.PreviousResponseID) != "" &&
		s.HasPreviousResponseBinding(ctx, req.GroupID, req.PreviousResponseID) {
		// A response produced during spillover still belongs to its serving
		// account, independently of the conversation's healthy binding.
		req.PreserveStickyBinding = req.PreserveStickyBinding || sticky != nil
		selection, _, err = scheduler.attemptPreviousResponseLayer(ctx, req, &decision)
		if err == nil && selection == nil {
			err = ErrNoAvailableAccounts
		}
		return
	}

	// At equal priority the owner sorts first, so Redis can keep a session
	// within one slot of the minimum without overriding an earlier priority.
	sort.SliceStable(candidates, func(i, j int) bool {
		a, b := candidates[i], candidates[j]
		if a.Priority != b.Priority {
			return a.Priority < b.Priority
		}
		aSticky, bSticky := a.ID == req.StickyAccountID, b.ID == req.StickyAccountID
		if aSticky != bSticky {
			return aSticky
		}
		if a.reset7d != b.reset7d {
			return a.reset7d < b.reset7d
		}
		if a.reset5h != b.reset5h {
			return a.reset5h < b.reset5h
		}
		return s.isBetterAccount(a.Account, b.Account)
	})
	decision.Layer = openAIAccountScheduleLayerLoadBalance
	decision.CandidateCount = len(candidates)
	decision.TopK = len(candidates)
	limits := make([]AccountWithConcurrency, 0, len(candidates))
	for _, a := range candidates {
		limits = append(limits, AccountWithConcurrency{
			ID: a.ID, MaxConcurrency: a.ConcurrencyLimit(), SessionOwner: a.ID == req.StickyAccountID,
		})
	}
	for len(limits) > 0 {
		id, release, acquireErr := s.concurrencyService.acquireLeastBusy(ctx, cache, limits)
		if acquireErr != nil {
			return nil, decision, true, acquireErr
		}
		if id == 0 {
			break
		}
		i := 0
		for i < len(limits) && limits[i].ID != id {
			i++
		}
		if i == len(limits) {
			release()
			return nil, decision, true, ErrNoAvailableAccounts
		}
		fresh := s.resolveFreshSchedulableOpenAIAccount(ctx, candidates[i].Account, req.Platform, req.RequestedModel, req.RequireCompact, req.RequiredCapability)
		fresh = s.recheckSelectedOpenAIAccountFromDB(ctx, fresh, req.GroupID, req.Platform, req.RequestedModel, req.RequireCompact, req.RequiredCapability)
		if ctx.Err() != nil {
			release()
			return nil, decision, true, ctx.Err()
		}
		if fresh == nil || automaticCandidateAt(fresh, time.Now()).exhausted() ||
			!scheduler.isAccountTransportCompatible(fresh, req.RequiredTransport) ||
			!scheduler.isAccountRequestCompatible(ctx, fresh, req) || (req.RequireCompact && openAICompactSupportTier(fresh) == 0) {
			// The snapshot may lag a manual pause or a new upstream rate limit.
			release()
			if id == req.StickyAccountID {
				sticky = nil
			}
			limits = append(limits[:i], limits[i+1:]...)
			candidates = append(candidates[:i], candidates[i+1:]...)
			continue
		}
		if limit := fresh.ConcurrencyLimit(); limit != limits[i].MaxConcurrency {
			release()
			limits[i].MaxConcurrency = limit
			continue
		}
		// An eligible owner with equal or better priority could only lose on
		// live load or capacity. Keep its binding for the next turn.
		spillover := sticky != nil && id != sticky.ID && sticky.Priority <= fresh.Priority
		if req.SessionHash != "" && !req.PreserveStickyBinding && !spillover {
			_ = s.bindOpenAIStickySessionDuringSelection(ctx, req.GroupID, req.SessionHash, id)
		}
		decision.SelectedAccountID, decision.SelectedAccountType = fresh.ID, fresh.Type
		decision.StickySessionHit = id == req.StickyAccountID
		// The DB recheck has already returned the full, current account.
		selection = attachSelectionProfitGate(ctx, &AccountSelectionResult{
			Account: fresh, Acquired: true, ReleaseFunc: release,
			stickySpillover: spillover,
		})
		return
	}
	return nil, decision, true, ErrNoAvailableAccounts
}
