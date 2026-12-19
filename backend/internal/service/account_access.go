package service

import (
	"context"
	"strings"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

type AccountAccessIssue struct {
	Category string
	JobID    int64
}

func (issue AccountAccessIssue) Err() error {
	switch issue.Category {
	case "verification":
		return infraerrors.Conflict("ACCOUNT_VERIFICATION_REQUIRED", "该账号需二验，请手动重新登录")
	case "deleted":
		return infraerrors.Conflict("OPENAI_ACCOUNT_DELETED", UpstreamDeletedMessage)
	}
	return nil
}

type accountAccessReader interface {
	AccountAccessIssues(context.Context, []int64) (map[int64]AccountAccessIssue, error)
}

func accountAccessIssues(ctx context.Context, repo AccountRepository, ids []int64) (map[int64]AccountAccessIssue, error) {
	if reader, ok := repo.(accountAccessReader); ok && len(ids) != 0 {
		return reader.AccountAccessIssues(ctx, ids)
	}
	return nil, nil
}

func checkAccountAccess(ctx context.Context, repo AccountRepository, id int64) error {
	issues, err := accountAccessIssues(ctx, repo, []int64{id})
	if err != nil {
		return err
	}
	return issues[id].Err()
}

// Both admin token refresh routes must check before using the stored token.
func (s *adminServiceImpl) CheckAccountAccess(ctx context.Context, id int64) error {
	return checkAccountAccess(ctx, s.accountRepo, id)
}

func CheckAdminAccountAccess(ctx context.Context, admin AdminService, id int64) error {
	if checker, ok := admin.(interface {
		CheckAccountAccess(context.Context, int64) error
	}); ok {
		return checker.CheckAccountAccess(ctx, id)
	}
	return nil
}

// Verify only the newly submitted token. A cached token, an ordinary refresh,
// or a successful response with no quota windows cannot release the hold.
func (s *adminServiceImpl) verifyManualAccess(ctx context.Context, a *Account, input *UpdateAccountInput) (int64, error) {
	issues, err := accountAccessIssues(ctx, s.accountRepo, []int64{a.ID})
	if err != nil {
		return 0, err
	}
	issue := issues[a.ID]
	if input.ManualReauthorization && issue.Category == "" {
		return 0, infraerrors.Conflict("REAUTH_STATE_CHANGED", "账号验证状态已变化，请刷新后重试")
	}
	if issue.Category != "verification" || !input.ManualReauthorization || input.Type != AccountTypeOAuth || issue.JobID == 0 {
		return 0, issue.Err()
	}
	token, _ := input.Credentials["access_token"].(string)
	token = strings.TrimSpace(token)
	if token == "" || token == a.GetOpenAIAccessToken() || !SameLiteIdentity(a, input.Credentials) {
		return 0, infraerrors.BadRequest("INVALID_REAUTHORIZATION", "请使用原账号重新登录并完成验证")
	}
	id := a.GetChatGPTAccountID()
	if id == "" {
		if a.GetCredential("email") == "" && a.GetExtraString("email_address") == "" {
			return 0, infraerrors.BadRequest("INVALID_REAUTHORIZATION", "缺少原账号身份，无法核对登录结果")
		}
		id, _ = input.Credentials["chatgpt_account_id"].(string)
	}
	proxy := ""
	if a.ProxyID != nil {
		if a.Proxy == nil || a.Proxy.URL() == "" {
			return 0, infraerrors.Conflict("REAUTH_PROXY_UNAVAILABLE", "无法使用账号代理验证登录")
		}
		proxy = a.Proxy.URL()
	}
	unconfirmed := infraerrors.Conflict("REAUTH_UNCONFIRMED", "新登录未通过上游验证，账号仍需二验")
	if s.privacyClientFactory == nil || strings.TrimSpace(id) == "" {
		return 0, unconfirmed
	}
	client, err := s.privacyClientFactory(proxy)
	if err != nil {
		return 0, unconfirmed
	}
	ctx, cancel := context.WithTimeout(ctx, openaiQuotaUpstreamTimeout)
	defer cancel()
	var usage OpenAIQuotaUsage
	resp, err := client.R().SetContext(ctx).SetHeaders(buildCodexCommonHeaders(token, id, a.IsChatGPTAccountFedRAMP())).
		SetSuccessResult(&usage).Get(chatGPTUsageURL)
	if err != nil || !resp.IsSuccessState() || !hasOpenAIQuotaObservation(buildOpenAIAutoResetUsageUpdates(&usage, time.Now())) {
		return 0, unconfirmed
	}
	if (usage.AccountID != "" && usage.AccountID != id) ||
		!SameLiteIdentity(a, map[string]any{"chatgpt_account_id": id, "email": usage.Email}) {
		return 0, infraerrors.BadRequest("INVALID_REAUTHORIZATION", "上游返回的登录身份与原账号不符")
	}
	return issue.JobID, nil
}
