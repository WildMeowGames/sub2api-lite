package service

import (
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
