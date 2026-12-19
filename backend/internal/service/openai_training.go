package service

import (
	"context"
	"log/slog"
	"maps"
	"net/http"
	"sync"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

type TrainingSettings struct {
	Enabled   bool `json:"enabled"`
	Confirmed int  `json:"confirmed"`
	Pending   int  `json:"pending"`
	Failed    int  `json:"failed"`
}

type trainingQueue interface {
	PendingTrainingIDs(context.Context) ([]int64, error)
}

// Only the synced result is per-account. Lite applies the global choice at
// insertion, including direct SQL inserts made by the inventory login worker.
func prepareTrainingForCreate(extra map[string]any) (map[string]any, error) {
	allowed, ok := extra["training_allowed"].(bool)
	if !ok {
		if _, supplied := extra["training_allowed"]; supplied {
			return nil, infraerrors.BadRequest("INVALID_TRAINING_ALLOWED", "training_allowed must be a boolean")
		}
		switch extra["privacy_mode"] {
		case PrivacyModeTrainingOff, PrivacyModeFailed, PrivacyModeCFBlocked:
			allowed = false // 旧版只有关闭操作，失败也要保留关闭意图。
		default:
			allowed = true
		}
	}
	out := maps.Clone(extra)
	if out == nil {
		out = make(map[string]any)
	}
	out["training_allowed"] = allowed
	out["privacy_mode"] = PrivacyModePending
	return out, nil
}

func preserveTrainingSettings(dst, current map[string]any) {
	for _, key := range []string{"privacy_mode", "training_allowed"} {
		if v, ok := current[key]; ok {
			dst[key] = v
		} else {
			delete(dst, key)
		}
	}
}

// 老账号没有设置记录时，刷新令牌不应替用户作出选择。
func pendingTraining(extra map[string]any) (allowed, pending bool) {
	allowed, saved := extra["training_allowed"].(bool)
	switch extra["privacy_mode"] {
	case PrivacyModeFailed, PrivacyModeCFBlocked:
		return allowed, true
	case PrivacyModePending:
		return allowed, saved
	default:
		return false, false
	}
}

func (s *adminServiceImpl) SetOpenAITraining(ctx context.Context, account *Account, allowed bool) error {
	if _, global := s.accountRepo.(trainingQueue); global {
		return infraerrors.Conflict("GLOBAL_TRAINING_SETTING", "请在系统设置中统一修改训练数据共享")
	}
	_, err := syncOpenAITraining(ctx, s.accountRepo, s.proxyRepo, s.privacyClientFactory, account, &allowed)
	return err
}

// One bounded worker drains durable pending rows, including imports and
// inventory logins. Failed rows wait for a credential refresh or another save.
func (s *TokenRefreshService) runTrainingSync(queue trainingQueue) {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-s.runCtx.Done():
			return
		case <-ticker.C:
			ctx, cancel := context.WithTimeout(s.runCtx, 5*time.Second)
			ids, err := queue.PendingTrainingIDs(ctx)
			cancel()
			if err != nil {
				if s.runCtx.Err() == nil {
					slog.Warn("training_queue_read_failed", "error", err)
				}
				continue
			}
			for _, id := range ids {
				if s.runCtx.Err() != nil {
					return
				}
				ctx, cancel := context.WithTimeout(s.runCtx, 20*time.Second)
				_, err := syncCurrentTraining(ctx, s.accountRepo, s.proxyRepo, s.privacyClientFactory, id, nil, true)
				cancel()
				if err != nil && s.runCtx.Err() == nil {
					slog.Warn("training_sync_failed", "account_id", id, "error", err)
				}
			}
		}
	}
}

func (s *adminServiceImpl) EnsureOpenAIPrivacy(ctx context.Context, account *Account) string {
	mode, err := syncOpenAITraining(ctx, s.accountRepo, s.proxyRepo, s.privacyClientFactory, account, nil)
	if err != nil {
		slog.Warn("openai_training_sync_failed", "account_id", account.ID, "error", err)
	}
	return mode
}

// 同一账号的创建、手动保存、刷新重试串行执行。锁内重读，丢弃过期的刷新快照。
var trainingLocks [128]sync.Mutex

func supportsTraining(a *Account) bool {
	return a != nil && a.Platform == PlatformOpenAI && a.Type == AccountTypeOAuth && !a.IsCredentialShadow() && !a.IsSyntheticUITest()
}

func syncOpenAITraining(ctx context.Context, repo AccountRepository, proxies ProxyRepository, factory PrivacyClientFactory, account *Account, choice *bool) (string, error) {
	invalid := infraerrors.BadRequest("INVALID_TRAINING_ACCOUNT", "Training settings require an OpenAI OAuth account with its own credentials")
	if !supportsTraining(account) {
		if choice == nil {
			return "", nil
		}
		return "", invalid
	}
	if _, pending := pendingTraining(account.Extra); choice == nil && !pending {
		return "", nil
	}
	return syncCurrentTraining(ctx, repo, proxies, factory, account.ID, choice, false)
}

func syncCurrentTraining(ctx context.Context, repo AccountRepository, proxies ProxyRepository, factory PrivacyClientFactory, id int64, choice *bool, pendingOnly bool) (string, error) {
	lock := &trainingLocks[uint64(id)%uint64(len(trainingLocks))]
	lock.Lock()
	defer lock.Unlock()

	current, err := repo.GetByID(ctx, id)
	if err != nil {
		return "", err
	}
	if !supportsTraining(current) {
		return "", infraerrors.BadRequest("INVALID_TRAINING_ACCOUNT", "Training requires an OpenAI OAuth account with its own credentials")
	}
	// Check again under the lock, including direct retries after token refresh.
	if _, lite := repo.(accountAccessReader); lite {
		if !current.IsActive() || current.GetOpenAIAccessToken() == "" {
			return "", nil
		}
		issues, err := accountAccessIssues(ctx, repo, []int64{id})
		if err != nil || issues[id].Category != "" {
			return "", err
		}
	}
	// A create or credential refresh may already have handled this queue entry.
	if pendingOnly && current.Extra["privacy_mode"] != PrivacyModePending {
		return "", nil
	}
	allowed, pending := pendingTraining(current.Extra)
	if choice != nil {
		allowed = *choice
		// 先保存待同步选择，避免请求已生效但写库失败后还显示旧状态。
		if err := repo.UpdateExtra(ctx, current.ID, map[string]any{"training_allowed": allowed, "privacy_mode": PrivacyModePending}); err != nil {
			return "", err
		}
	} else if !pending {
		return "", nil
	}

	mode := PrivacyModeFailed
	proxyURL := ""
	if current.ProxyID != nil {
		if proxies != nil {
			if proxy, lookupErr := proxies.GetByID(ctx, *current.ProxyID); lookupErr == nil && proxy != nil {
				proxyURL = proxy.URL()
			}
		}
	}
	if current.ProxyID == nil || proxyURL != "" {
		mode = setOpenAITraining(ctx, factory, current.GetCredential("access_token"), proxyURL, allowed)
	}
	if ctx.Err() != nil && mode != trainingMode(allowed) {
		return "", ctx.Err()
	}
	// 上游超时或客户端断开也要尽量记录本次结果。
	saveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if store, ok := repo.(interface {
		SaveTrainingResult(context.Context, int64, string, bool, string) (bool, error)
	}); ok {
		saved, saveErr := store.SaveTrainingResult(saveCtx, current.ID, current.GetOpenAIAccessToken(), allowed, mode)
		if saveErr != nil || !saved {
			return "", saveErr
		}
	} else if saveErr := repo.UpdateExtra(saveCtx, current.ID, map[string]any{"training_allowed": allowed, "privacy_mode": mode}); saveErr != nil {
		return "", saveErr
	}
	if mode != trainingMode(allowed) {
		return mode, infraerrors.New(http.StatusBadGateway, "OPENAI_TRAINING_UNCONFIRMED", "OpenAI did not confirm the training data sharing setting")
	}
	return mode, nil
}
