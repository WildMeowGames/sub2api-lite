package service

import (
	"context"
	"encoding/json"
	"errors"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"net"
	"strings"
	"testing"
	"time"
)

func TestLiteRenewalIdentity(t *testing.T) {
	a := &Account{Platform: PlatformOpenAI, Type: AccountTypeOAuth, Status: StatusError, ErrorMessage: OpenAIAuthFailureMessage, Credentials: map[string]any{
		"email": "demo@example.invalid", "chatgpt_account_id": "expected", "access_token": "rejected", "refresh_token": "dummy",
	}}
	if SameLiteIdentity(a, map[string]any{"chatgpt_account_id": "wrong"}) || SameLiteIdentity(a, map[string]any{"email": "demo@example.invalid"}) {
		t.Fatal("accepted another or unidentified account")
	}
	if !SameLiteIdentity(a, map[string]any{"chatgpt_account_id": "expected", "email": "DEMO@example.invalid"}) {
		t.Fatal("same owner refused")
	}
	executor := liteForcedRenewal{rejected: "rejected"}
	if !executor.NeedsRefresh(a, time.Minute) {
		t.Fatal("401 was ignored")
	}
	a.Credentials["access_token"] = "next"
	if executor.NeedsRefresh(a, time.Minute) {
		t.Fatal("would rotate an already renewed token")
	}
}

type liteJournalRepo struct {
	AccountRepository
	account *Account
	events  []LiteActivity
}

func (r *liteJournalRepo) GetByID(context.Context, int64) (*Account, error) { return r.account, nil }
func (r *liteJournalRepo) AddActivity(_ context.Context, a LiteActivity) error {
	r.events = append(r.events, a)
	return nil
}
func TestLiteRenewalJournal(t *testing.T) {
	repo := &liteJournalRepo{account: &Account{ID: 4, Platform: PlatformOpenAI, Type: AccountTypeOAuth, Status: StatusError,
		ErrorMessage: OpenAIAuthFailureMessage, Credentials: map[string]any{"access_token": "private-sample"}}}
	s := &AccountUsageService{accountRepo: repo, openAIQuotaService: &OpenAIQuotaService{}}
	state, reason := s.handleRenewal(context.Background(), LiteRenewal{ID: 5, AccountID: 4, Renew: true, Attempt: 2, Trace: "test-trace"})
	if state != "login" || reason != "authorization" || len(repo.events) != 2 || repo.events[1].Reason != "relogin" {
		t.Fatalf("%s %s %+v", state, reason, repo.events)
	}
	for _, a := range repo.events {
		if a.Trace != "test-trace" || a.JobID != 5 || a.AccountID != 4 || a.Info.Attempt != 2 || a.Info.BudgetMS != 75000 {
			t.Fatal(a)
		}
	}
	payload, _ := json.Marshal(repo.events)
	if strings.Contains(string(payload), "private-sample") {
		t.Fatal("unexpected credential in journal")
	}
}
func TestLiteFailureClassifiesWrappedErrors(t *testing.T) {
	for _, tt := range []struct {
		err    error
		reason string
	}{
		{context.DeadlineExceeded, "timeout"}, {context.Canceled, "interrupted"},
		{&net.DNSError{Err: "secret-sample", Name: "private.local"}, "dns"},
		{infraerrors.New(403, "FORBIDDEN", "secret-sample"), "forbidden"},
		{infraerrors.New(502, "OPENAI_OAUTH_PROXY_REQUIRED", "secret-sample"), "proxy"},
		{infraerrors.New(429, "private details", "secret-sample"), "throttled"},
		{errors.New("secret-sample"), "fallback"},
		{infraerrors.New(410, "OPENAI_ACCOUNT_DELETED", "secret-sample").WithCause(&OAuthDeletion{Reason: "account_deactivated"}), "account_deactivated"},
		{&OAuthDeletion{Reason: "account_deleted"}, "account_deleted"},
	} {
		var a LiteActivity
		a.Failure(tt.err, "fallback")
		raw, _ := json.Marshal(a)
		if a.Reason != tt.reason || a.Info.ErrorType == "" || strings.Contains(string(raw), "secret-sample") || strings.Contains(string(raw), "private") {
			t.Fatal(string(raw))
		}
	}
}

func TestLiteRecoveryQueuePolicy(t *testing.T) {
	j := LiteRenewal{Renew: true}
	for i, delay := range []int{30, 120, 600, 0} {
		j.Retries = i
		stage, seconds := j.NextAttempt("failed", "busy")
		if seconds != delay || (seconds > 0 && stage != "renew") {
			t.Fatal(i, stage, seconds)
		}
	}
	j.Retries = 0
	if stage, _ := j.NextAttempt("failed", "network"); stage != "verify" {
		t.Fatal("uncertain rotation must be verified first")
	}
	if stage, seconds := j.NextAttempt("login", "authorization"); stage != "login" || seconds != 0 {
		t.Fatal("password login must use the login queue")
	}
	a := &Account{Status: StatusError, Platform: PlatformOpenAI, Type: AccountTypeOAuth, ErrorMessage: UpstreamDeletedMessage}
	if AccountOverviewAt(a, time.Now()).Category != "abnormal" {
		t.Fatal("an error message alone must not be deletion evidence")
	}
	a.ErrorMessage = OpenAIAuthFailureMessage
	if AccountOverviewAt(a, time.Now()).Category != "abnormal" {
		t.Fatal("401 is not a deletion")
	}
}

type liteGatewayRecorder struct {
	AccountRepository
	id       int64
	rejected bool
}

func (r *liteGatewayRecorder) RecordOpenAIQuotaAuth(_ context.Context, id int64, token string, rejected bool) error {
	r.id = id
	r.rejected = rejected && token == "demo"
	return nil
}
func TestLiteGateway401UsesSameRecoveryPath(t *testing.T) {
	repo := new(liteGatewayRecorder)
	a := &Account{ID: 7, Platform: PlatformOpenAI, Type: AccountTypeOAuth, Status: StatusActive, Credentials: map[string]any{"access_token": "demo"}}
	s := &RateLimitService{accountRepo: repo}
	if !s.HandleUpstreamError(context.Background(), a, 401, nil, []byte("{}")) || repo.id != 7 || !repo.rejected {
		t.Fatal("401 must be recorded for the precise account and rejected credential")
	}
}
func TestLiteRenewalNeverRotatesNewerCredentials(t *testing.T) {
	repo := &liteJournalRepo{account: &Account{ID: 7, Platform: PlatformOpenAI, Type: AccountTypeOAuth, Status: StatusError, ErrorMessage: OpenAIAuthFailureMessage, Credentials: map[string]any{"access_token": "changed"}}}
	s := &AccountUsageService{accountRepo: repo, openAIQuotaService: &OpenAIQuotaService{}}
	state, reason := s.handleRenewal(context.Background(), LiteRenewal{ID: 3, AccountID: 7, Renew: true, Version: "stale"})
	if state != "verify" || reason != "changed" {
		t.Fatal(state, reason)
	}
}
