package admin

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestApplyOAuthCredentialsPreservesExistingNonAuthCredentials(t *testing.T) {
	gin.SetMode(gin.TestMode)
	stub := newStubAdminService()
	stub.getAccountResult = &service.Account{
		ID:       1,
		Platform: service.PlatformOpenAI,
		Type:     service.AccountTypeOAuth,
		Credentials: map[string]any{
			"access_token":  "old-token",
			"refresh_token": "old-refresh-token",
			"model_mapping": map[string]any{"gpt-5": "gpt-5"},
			"account_id":    "existing-account-id",
			"password":      "must-not-survive",
			"sso_token":     "must-not-survive",
			"cookie":        "must-not-survive",
		},
	}
	handler := NewAccountHandler(stub, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil)
	router := gin.New()
	router.POST("/accounts/:id/apply-oauth-credentials", handler.ApplyOAuthCredentials)
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/accounts/1/apply-oauth-credentials", bytes.NewBufferString(
		`{"type":"oauth","credentials":{"access_token":"new-token","refresh_token":"new-refresh-token"}}`,
	))
	request.Header.Set("Content-Type", "application/json")

	router.ServeHTTP(recorder, request)

	require.Equal(t, http.StatusOK, recorder.Code)
	require.Equal(t, 1, stub.updateAccountCalls)
	require.False(t, stub.lastUpdateAccountInput.ManualReauthorization)
	require.Equal(t, map[string]any{
		"access_token":  "new-token",
		"refresh_token": "new-refresh-token",
		"model_mapping": map[string]any{"gpt-5": "gpt-5"},
		"account_id":    "existing-account-id",
	}, stub.lastUpdateAccountInput.Credentials)
}

type verificationAdminStub struct{ *stubAdminService }

func (s *verificationAdminStub) CheckAccountAccess(context.Context, int64) error {
	return (service.AccountAccessIssue{Category: "verification", JobID: 12}).Err()
}

type verificationCodeClient struct{ service.OpenAIOAuthClient }

func (verificationCodeClient) ExchangeCode(context.Context, string, string, string, string, string) (*openai.TokenResponse, error) {
	return &openai.TokenResponse{AccessToken: "server-exchanged-token"}, nil
}

func TestLiteVerificationOnlyAcceptsFreshAuthorizationCode(t *testing.T) {
	gin.SetMode(gin.TestMode)
	stub := &verificationAdminStub{newStubAdminService()}
	stub.getAccountResult = &service.Account{ID: 1, Platform: service.PlatformOpenAI, Type: service.AccountTypeOAuth,
		Status: service.StatusError, ErrorMessage: "HTTP 401"}
	oauth := service.NewOpenAIOAuthService(nil, verificationCodeClient{})
	t.Cleanup(oauth.Stop)
	session, err := oauth.GenerateAuthURL(t.Context(), nil, "", service.PlatformOpenAI)
	require.NoError(t, err)
	u, err := url.Parse(session.AuthURL)
	require.NoError(t, err)
	login := map[string]string{"session_id": session.SessionID, "code": "test-code", "state": "wrong"}
	body := map[string]any{"type": "oauth", "authorization": login}
	handler := &AccountHandler{adminService: stub, openaiOAuthService: oauth}
	router := gin.New()
	router.POST("/accounts/:id/apply-oauth-credentials", handler.ApplyOAuthCredentials)
	submit := func() int {
		payload, err := json.Marshal(body)
		require.NoError(t, err)
		recorder := httptest.NewRecorder()
		request := httptest.NewRequest(http.MethodPost, "/accounts/1/apply-oauth-credentials", bytes.NewReader(payload))
		request.Header.Set("Content-Type", "application/json")
		router.ServeHTTP(recorder, request)
		return recorder.Code
	}
	require.Equal(t, http.StatusBadRequest, submit())
	login["state"] = u.Query().Get("state")
	body["credentials"] = map[string]string{"access_token": "client-supplied"}
	require.Equal(t, http.StatusBadRequest, submit())
	delete(body, "credentials")
	require.Zero(t, stub.updateAccountCalls)
	require.Equal(t, http.StatusOK, submit())
	require.True(t, stub.lastUpdateAccountInput.ManualReauthorization)
	require.Equal(t, "server-exchanged-token", stub.lastUpdateAccountInput.Credentials["access_token"])
	require.Equal(t, http.StatusBadRequest, submit())
	require.Equal(t, 1, stub.updateAccountCalls)
}
