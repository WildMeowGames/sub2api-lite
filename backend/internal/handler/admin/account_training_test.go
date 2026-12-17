package admin

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type trainingAdminStub struct {
	*stubAdminService
	writeErr  error
	skipWrite bool
	calls     int
}

func (s *trainingAdminStub) SetOpenAITraining(_ context.Context, a *service.Account, allowed bool) error {
	s.calls++
	if s.skipWrite || s.writeErr != nil {
		return s.writeErr
	}
	mode := service.PrivacyModeTrainingOff
	if allowed {
		mode = service.PrivacyModeTrainingOn
	}
	a.Extra = map[string]any{"privacy_mode": mode, "training_allowed": allowed}
	return nil
}

func TestAccountTrainingSettings(t *testing.T) {
	for _, tc := range []struct {
		body string
		code int
		mode string
	}{
		{`{"training_allowed":true}`, 200, "training_on"},
		{`{"training_allowed":false}`, 200, "training_off"},
		{"", 400, ""},
		{"{}", 400, ""},
		{`{"training_allowed":null}`, 400, ""},
		{`{"training_allowed":"true"}`, 400, ""},
		{`{"training_allowed":true}`, 502, ""},
		{`{"training_allowed":true}`, 409, ""},
	} {
		row := &service.Account{ID: 1, Name: "mock", Type: service.AccountTypeOAuth, Platform: service.PlatformOpenAI}
		stub := &trainingAdminStub{stubAdminService: &stubAdminService{getAccountResult: row}, skipWrite: tc.code == 409}
		if tc.code == 502 {
			stub.writeErr = errors.New("mock failure")
		}
		h := &AccountHandler{adminService: stub}
		router := gin.New()
		router.POST("/:id/set-privacy", h.SetPrivacy)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/1/set-privacy", strings.NewReader(tc.body)))
		if tc.code == 502 {
			require.GreaterOrEqual(t, rec.Code, 500)
		} else {
			require.Equal(t, tc.code, rec.Code, rec.Body.String())
		}
		if tc.code == 400 {
			require.Zero(t, stub.calls)
		}
		if tc.mode != "" {
			require.Contains(t, rec.Body.String(), tc.mode)
		}
	}
}

func TestAccountTrainingReauthIgnoresStaleChoice(t *testing.T) {
	stub := newStubAdminService()
	stub.getAccountResult = &service.Account{
		ID: 12, Type: service.AccountTypeOAuth, Platform: service.PlatformOpenAI,
		Extra: map[string]any{"training_allowed": true, "privacy_mode": "training_on"},
	}
	h := &AccountHandler{adminService: stub}
	router := gin.New()
	router.POST("/:id/reauth", h.ApplyOAuthCredentials)
	rec := httptest.NewRecorder()
	body := `{"type":"oauth","credentials":{"access_token":"new-mock"},"extra":{"privacy_mode":"training_off","training_allowed":false}}`
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/12/reauth", strings.NewReader(body)))
	require.Equal(t, http.StatusOK, rec.Code)
	require.Equal(t, 1, stub.updateAccountCalls)
	require.Zero(t, stub.updateAccountExtraCalls)
}
