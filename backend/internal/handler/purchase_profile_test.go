package handler

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/repository"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type profileSettings struct {
	service.SettingRepository
	value string
}

func (s *profileSettings) GetValue(context.Context, string) (string, error) {
	if s.value == "" {
		return "", service.ErrSettingNotFound
	}
	return s.value, nil
}

func (s *profileSettings) Set(_ context.Context, _ string, value string) error {
	s.value = value
	return nil
}

func (s *profileSettings) Delete(context.Context, string) error {
	s.value = ""
	return nil
}

func TestPurchaseProfile(t *testing.T) {
	cfg := &config.Config{}
	cfg.Totp.EncryptionKey = strings.Repeat("47", 32)
	cipher, err := repository.NewAESEncryptor(cfg)
	require.NoError(t, err)
	repo := &profileSettings{}
	h := &WorkspaceHandler{settings: repo, cipher: cipher}
	read := func() *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest("POST", "/procurement/profile/read", nil)
		h.ReadPurchaseProfile(c)
		return w
	}
	save := func(body string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest("PUT", "/procurement/profile", strings.NewReader(body))
		c.Request.Header.Set("Content-Type", "application/json")
		h.SavePurchaseProfile(c)
		return w
	}
	empty := read()
	require.Equal(t, 200, empty.Code)
	require.Equal(t, "no-store", empty.Header().Get("Cache-Control"))
	input := `{"email":"local@example.org","contact":"test-value","password":"682957"}`
	saved := save(input)
	require.Equal(t, 200, saved.Code)
	require.NotEmpty(t, repo.value)
	for _, value := range []string{"local@example.org", "test-value", "682957"} {
		require.NotContains(t, repo.value, value)
		require.NotContains(t, saved.Body.String(), value)
	}
	for _, weak := range []string{"123456", "654321", "111111"} {
		require.Equal(t, 400, save(`{"password":"`+weak+`"}`).Code)
	}
	require.Equal(t, 400, save(`{"email":"invalid"}`).Code)
	require.Equal(t, 400, save(`{"contact":"abc"}`).Code)
	require.JSONEq(t, `{"code":0,"message":"success","data":`+input+`}`, read().Body.String())
	require.Equal(t, 200, save(`{"email":"","contact":"","password":""}`).Code)
	require.Empty(t, repo.value)
	require.JSONEq(t, empty.Body.String(), read().Body.String())
}
