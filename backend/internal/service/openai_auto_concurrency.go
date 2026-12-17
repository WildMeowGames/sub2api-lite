package service

import (
	"context"
	"sort"
	"strings"
	"time"
)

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
	candidates := make([]*Account, 0, len(accounts))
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
		candidates = append(candidates, a)
	}
	if !handled {
		return
	}
	defer func() { decision.LatencyMs = time.Since(start).Milliseconds() }()
	// A continuation which needs the original response must never be moved to
	// a less busy account. Use the normal owner checks and fixed-owner wait plan.
	if !req.PreviousResponseCanMove && strings.TrimSpace(req.PreviousResponseID) != "" &&
		s.HasPreviousResponseBinding(ctx, req.GroupID, req.PreviousResponseID) {
		selection, _, err = scheduler.attemptPreviousResponseLayer(ctx, req, &decision)
		if err == nil && selection == nil {
			err = ErrNoAvailableAccounts
		}
		return
	}

	// Redis compares real slot counts first. The order here only breaks ties.
	sort.SliceStable(candidates, func(i, j int) bool {
		a, b := candidates[i], candidates[j]
		if s.isBetterAccount(a, b) {
			return true
		}
		if s.isBetterAccount(b, a) {
			return false
		}
		return a.ID == req.StickyAccountID && b.ID != req.StickyAccountID
	})
	decision.Layer = openAIAccountScheduleLayerLoadBalance
	decision.CandidateCount = len(candidates)
	decision.TopK = len(candidates)
	limits := make([]AccountWithConcurrency, 0, len(candidates))
	for _, a := range candidates {
		limits = append(limits, AccountWithConcurrency{ID: a.ID, MaxConcurrency: a.ConcurrencyLimit()})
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
		fresh := s.resolveFreshSchedulableOpenAIAccount(ctx, candidates[i], req.Platform, req.RequestedModel, req.RequireCompact, req.RequiredCapability)
		fresh = s.recheckSelectedOpenAIAccountFromDB(ctx, fresh, req.GroupID, req.Platform, req.RequestedModel, req.RequireCompact, req.RequiredCapability)
		if ctx.Err() != nil {
			release()
			return nil, decision, true, ctx.Err()
		}
		if fresh == nil || !scheduler.isAccountTransportCompatible(fresh, req.RequiredTransport) ||
			!scheduler.isAccountRequestCompatible(ctx, fresh, req) || (req.RequireCompact && openAICompactSupportTier(fresh) == 0) {
			// The snapshot may lag a manual pause or a new upstream rate limit.
			release()
			limits = append(limits[:i], limits[i+1:]...)
			candidates = append(candidates[:i], candidates[i+1:]...)
			continue
		}
		if limit := fresh.ConcurrencyLimit(); limit != limits[i].MaxConcurrency {
			release()
			limits[i].MaxConcurrency = limit
			continue
		}
		if req.SessionHash != "" && !req.PreserveStickyBinding {
			_ = s.bindOpenAIStickySessionDuringSelection(ctx, req.GroupID, req.SessionHash, id)
		}
		decision.SelectedAccountID, decision.SelectedAccountType = fresh.ID, fresh.Type
		decision.StickySessionHit = id == req.StickyAccountID
		// The DB recheck has already returned the full, current account.
		selection = attachSelectionProfitGate(ctx, &AccountSelectionResult{
			Account: fresh, Acquired: true, ReleaseFunc: release,
		})
		return
	}
	return nil, decision, true, ErrNoAvailableAccounts
}
