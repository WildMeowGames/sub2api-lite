package service

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
)

type LiteLogin struct {
	ID, UnitID, OrderID, AccountID int64
	Attempt, Retries               int
	Trace, Email, Name, Sealed     string
	Version                        string
}

var ErrLiteLoginChanged = errors.New("login_changed")

func (j LiteLogin) RetryDelay(reason string) int {
	if j.Retries < 0 || j.Retries >= 3 {
		return 0
	}
	switch reason {
	case "network", "dns", "timeout", "transport", "tls", "interrupted", "throttled", "proxy", "proxy_unreachable", "upstream", "login_runtime":
		return [...]int{30, 120, 600}[j.Retries]
	}
	return 0
}

type liteLoginStore interface {
	ClaimLogin(context.Context) (LiteLogin, error)
	LoginProgress(context.Context, LiteLogin, string) error
	CompleteLogin(context.Context, LiteLogin, map[string]any) (int64, error)
	FailLogin(context.Context, LiteLogin, string) error
}

type liteLoginInput struct {
	Email        string `json:"email"`
	Password     string `json:"password"`
	TOTP         string `json:"totp_secret"`
	AuthorizeURL string `json:"authorize_url"`
	RedirectURI  string `json:"redirect_uri"`
	ProxyURL     string `json:"proxy_url,omitempty"`
}

func ParseLiteLogin(line, expected string) (liteLoginInput, error) {
	parts := strings.Split(strings.TrimSpace(line), "----")
	if len(parts) != 3 || !strings.Contains(parts[0], "@") || strings.TrimSpace(parts[1]) == "" {
		return liteLoginInput{}, errors.New("login_credentials_missing")
	}
	input := liteLoginInput{Email: strings.TrimSpace(parts[0]), Password: strings.TrimSpace(parts[1]), TOTP: strings.TrimSpace(parts[2])}
	if expected != "" && !strings.EqualFold(input.Email, strings.TrimSpace(expected)) {
		return liteLoginInput{}, ErrLiteIdentity
	}
	return input, nil
}

type liteLoginEvent struct {
	ErrorType string `json:"error_type"`
	ErrorCode string `json:"error_code"`
	Step      string `json:"step"`
	Reason    string `json:"reason"`
	Path      string `json:"path"`
	Status    int    `json:"status"`
	Code      string `json:"code"`
	State     string `json:"state"`
}

// One short-lived process owns one browser session. Passwords are passed over
// stdin, and only progress and the callback return over stdout.
func executeLiteLogin(ctx context.Context, input liteLoginInput, report func(liteLoginEvent)) (liteLoginEvent, error) {
	script := os.Getenv("LITE_LOGIN_SCRIPT")
	if script == "" {
		script = "tools/login/login.mjs"
	}
	cmd := exec.CommandContext(ctx, "node", script)
	data, err := json.Marshal(input)
	if err != nil {
		return liteLoginEvent{}, err
	}
	cmd.Stdin = strings.NewReader(string(data))
	cmd.Stderr = io.Discard
	output, err := cmd.StdoutPipe()
	if err != nil {
		return liteLoginEvent{}, errors.New("login_runtime")
	}
	if err = cmd.Start(); err != nil {
		return liteLoginEvent{}, errors.New("login_runtime")
	}
	var result liteLoginEvent
	failure := ""
	scanner := bufio.NewScanner(output)
	for scanner.Scan() {
		var event liteLoginEvent
		if json.Unmarshal(scanner.Bytes(), &event) != nil {
			continue
		}
		switch event.Step {
		case "login_callback":
			result = event
		case "login_failed":
			failure = event.Reason
		default:
			if strings.HasPrefix(event.Step, "login_") {
				report(event)
			}
		}
	}
	readErr := scanner.Err()
	waitErr := cmd.Wait()
	if ctx.Err() != nil {
		return result, ctx.Err()
	}
	if failure != "" {
		return result, errors.New(failure)
	}
	if readErr != nil || waitErr != nil || result.Code == "" || result.State == "" {
		return result, errors.New("login_runtime")
	}
	return result, nil
}

func (s *AccountUsageService) runInventoryLogin(parent context.Context) bool {
	store, ok := s.accountRepo.(liteLoginStore)
	if !ok || s.loginCipher == nil || s.openAIQuotaService == nil || s.openAIQuotaService.tokenProvider == nil {
		return false
	}
	oauth := s.openAIQuotaService.tokenProvider.openAIOAuthService
	if oauth == nil {
		return false
	}
	j, err := store.ClaimLogin(parent)
	if err != nil {
		RecordLiteActivity(s.accountRepo, LiteActivity{Scope: "authorization", Step: "claim_login", Outcome: "failed", Reason: "storage"})
		return false
	}
	if j.ID == 0 {
		return false
	}
	ctx, cancel := context.WithTimeout(parent, 2*time.Minute)
	defer cancel()
	started := time.Now()
	record := func(e liteLoginEvent) {
		a := LiteActivity{Trace: j.Trace, Scope: "authorization", Step: e.Step, AccountID: j.AccountID, OrderID: j.OrderID, JobID: j.ID,
			Outcome: "started", Reason: e.Reason, Info: LiteActivityInfo{UnitID: j.UnitID, Attempt: j.Attempt, Status: e.Status,
				Endpoint: e.Path, ErrorType: e.ErrorType, ErrorCode: e.ErrorCode, DurationMS: time.Since(started).Milliseconds()}}
		if e.Step == "login_diagnostic" {
			a.Outcome = "failed"
		}
		RecordLiteActivity(s.accountRepo, a)
		if err := store.LoginProgress(ctx, j, e.Step); err != nil {
			cancel()
		}
	}
	fail := func(reason string) {
		if parent.Err() != nil {
			return
		} // The durable lease lets the next process continue.
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			reason = "timeout"
		}
		saveCtx, stop := context.WithTimeout(context.WithoutCancel(parent), 5*time.Second)
		defer stop()
		if err := store.FailLogin(saveCtx, j, reason); err != nil {
			if errors.Is(err, ErrLiteLoginChanged) {
				reason = "changed"
			} else {
				RecordLiteActivity(s.accountRepo, LiteActivity{Trace: j.Trace, Scope: "authorization", Step: "save_login", AccountID: j.AccountID, OrderID: j.OrderID, JobID: j.ID, Outcome: "failed", Reason: "storage"})
			}
		}
		RecordLiteActivity(s.accountRepo, LiteActivity{Trace: j.Trace, Scope: "authorization", Step: "login_failed", AccountID: j.AccountID, OrderID: j.OrderID, JobID: j.ID,
			Outcome: "failed", Reason: reason, Info: LiteActivityInfo{UnitID: j.UnitID, Attempt: j.Attempt, RetryMS: int64(j.RetryDelay(reason)) * 1000, DurationMS: time.Since(started).Milliseconds()}})
	}
	line, err := s.loginCipher.Decrypt(j.Sealed)
	if err != nil {
		fail("login_credentials_missing")
		return true
	}
	input, err := ParseLiteLogin(line, j.Email)
	if err != nil {
		if errors.Is(err, ErrLiteIdentity) {
			fail("identity")
		} else {
			fail("login_credentials_missing")
		}
		return true
	}
	var proxyID *int64
	proxies, err := oauth.proxyRepo.ListActive(ctx)
	if err != nil {
		fail("proxy")
		return true
	}
	if len(proxies) > 0 {
		proxyID = &proxies[0].ID
		input.ProxyURL = proxies[0].URL()
	}
	auth, err := oauth.GenerateAuthURL(ctx, proxyID, "", PlatformOpenAI)
	if err != nil {
		fail("upstream")
		return true
	}
	defer oauth.sessionStore.Delete(auth.SessionID)
	input.AuthorizeURL, input.RedirectURI = auth.AuthURL, openai.DefaultRedirectURI
	callback, err := executeLiteLogin(ctx, input, record)
	if err != nil {
		fail(err.Error())
		return true
	}
	record(liteLoginEvent{Step: "login_exchange"})
	token, err := oauth.ExchangeCode(ctx, &OpenAIExchangeCodeInput{SessionID: auth.SessionID, Code: callback.Code, State: callback.State})
	if err != nil {
		var deleted *OAuthDeletion
		if errors.As(err, &deleted) && deleted.Email != "" && !strings.EqualFold(deleted.Email, input.Email) {
			fail("identity")
			return true
		}
		var a LiteActivity
		a.Failure(err, "login_exchange_failed")
		fail(a.Reason)
		return true
	}
	if token == nil || token.AccessToken == "" || token.RefreshToken == "" || token.ChatGPTAccountID == "" ||
		!strings.EqualFold(token.Email, input.Email) {
		fail("identity")
		return true
	}
	// Save the account and consume stock together. Losing the page or its HTTP
	// connection cannot leave a created account without its purchase source.
	saveCtx, stop := context.WithTimeout(context.WithoutCancel(parent), 8*time.Second)
	defer stop()
	aid, err := store.CompleteLogin(saveCtx, j, oauth.BuildAccountCredentials(token))
	if err != nil {
		if errors.Is(err, ErrLiteLoginChanged) {
			record(liteLoginEvent{Step: "login_changed", Reason: "changed"})
		} else if errors.Is(err, ErrLiteIdentity) {
			fail("identity")
		} else {
			fail("storage")
		}
		return true
	}
	RecordLiteActivity(s.accountRepo, LiteActivity{Trace: j.Trace, Scope: "authorization", Step: "login_complete", AccountID: aid, OrderID: j.OrderID, JobID: j.ID,
		Outcome: "ok", Info: LiteActivityInfo{UnitID: j.UnitID, Attempt: j.Attempt, DurationMS: time.Since(started).Milliseconds()}})
	return true
}
