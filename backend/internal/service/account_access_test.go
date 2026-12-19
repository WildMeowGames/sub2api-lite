//go:build unit

package service

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"
)

type accessTestRepo struct {
	*trainingTestRepo
	issue AccountAccessIssue
}

func (r *accessTestRepo) AccountAccessIssues(context.Context, []int64) (map[int64]AccountAccessIssue, error) {
	return map[int64]AccountAccessIssue{r.row.ID: r.issue}, nil
}

func TestLiteVerificationRequiresSuccessfulManualSignIn(t *testing.T) {
	r := &accessTestRepo{newTrainingTestRepo(), AccountAccessIssue{Category: "verification", JobID: 39}}
	a := r.row
	a.Credentials["chatgpt_account_id"] = "original"
	a.Status = StatusError
	a.Extra = map[string]any{"privacy_mode": PrivacyModePending, "training_allowed": true}
	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		requests.Add(1)
		w.Header().Set("Content-Type", "application/json")
		switch req.Header.Get("Authorization") {
		case "Bearer valid":
			_, _ = w.Write([]byte(`{"rate_limit":{"primary_window":{"used_percent":30,"limit_window_seconds":18000,"reset_after_seconds":120}}}`))
		case "Bearer mismatch":
			_, _ = w.Write([]byte(`{"account_id":"different","rate_limit":{"primary_window":{"used_percent":30,"limit_window_seconds":18000,"reset_after_seconds":120}}}`))
		case "Bearer empty":
			_, _ = w.Write([]byte(`{}`))
		default:
			w.WriteHeader(http.StatusUnauthorized)
		}
	}))
	defer srv.Close()
	s := &adminServiceImpl{accountRepo: r, privacyClientFactory: newQuotaRedirectingFactory(srv)}
	ctx := t.Context()
	input := &UpdateAccountInput{Type: AccountTypeOAuth, Credentials: map[string]any{"access_token": "valid", "chatgpt_account_id": "original"}}
	_, err := s.verifyManualAccess(ctx, a, input)
	require.Error(t, err)
	require.Error(t, s.CheckAccountAccess(ctx, a.ID))
	_, err = s.SetAccountSchedulable(ctx, a.ID, true)
	require.Error(t, err)
	_, err = s.ClearAccountError(ctx, a.ID)
	require.Error(t, err)
	usage := &AccountUsageService{accountRepo: r}
	_, err = usage.getOpenAIUsage(ctx, a, true)
	require.Error(t, err)
	for _, status := range []string{StatusError, StatusActive} {
		a.Status = status
		require.Empty(t, s.EnsureOpenAIPrivacy(ctx, a))
		_, err = syncCurrentTraining(ctx, r, nil, s.privacyClientFactory, a.ID, nil, true)
		require.NoError(t, err)
	}
	require.Zero(t, r.writes)
	input.ManualReauthorization = true
	for _, cred := range []map[string]any{
		{"access_token": "mock-access", "chatgpt_account_id": "original"},
		{"access_token": "valid", "chatgpt_account_id": "different"},
	} {
		copy := *input
		copy.Credentials = cred
		_, err = s.verifyManualAccess(ctx, a, &copy)
		require.Error(t, err)
	}
	require.Zero(t, requests.Load())
	for _, token := range []string{"invalid", "empty", "mismatch", "valid"} {
		input.Credentials["access_token"] = token
		job, err := s.verifyManualAccess(ctx, a, input)
		if token == "valid" {
			require.NoError(t, err)
			require.EqualValues(t, 39, job)
		} else {
			require.Error(t, err)
			require.Zero(t, job)
		}
	}
	r.issue.Category = "deleted"
	_, err = s.verifyManualAccess(ctx, a, input)
	require.Error(t, err)
	require.EqualValues(t, 4, requests.Load())
}
