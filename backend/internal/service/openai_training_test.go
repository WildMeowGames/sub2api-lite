//go:build unit

package service

import (
	"context"
	"errors"
	"maps"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
)

type trainingTestRepo struct {
	AccountRepository
	row            *Account
	writes, failAt int
}

func (r *trainingTestRepo) GetByID(_ context.Context, id int64) (*Account, error) {
	if id != r.row.ID {
		return nil, ErrAccountNotFound
	}
	out := *r.row
	out.Extra = maps.Clone(r.row.Extra)
	return &out, nil
}

func (r *trainingTestRepo) UpdateExtra(_ context.Context, id int64, extra map[string]any) error {
	r.writes++
	if id != r.row.ID || r.writes == r.failAt {
		return errors.New("mock write failed")
	}
	maps.Copy(r.row.Extra, extra)
	return nil
}

func newTrainingTestRepo() *trainingTestRepo {
	return &trainingTestRepo{row: &Account{ID: 14, Platform: PlatformOpenAI, Type: AccountTypeOAuth,
		Credentials: map[string]any{"access_token": "mock-access"}, Extra: map[string]any{"note": "keep"}}}
}

func TestOpenAITrainingCreateAndPreserve(t *testing.T) {
	for _, tc := range []struct {
		extra   map[string]any
		allowed bool
	}{
		{nil, true},
		{map[string]any{"training_allowed": false}, false},
		{map[string]any{"privacy_mode": PrivacyModeTrainingOff}, false},
		{map[string]any{"privacy_mode": PrivacyModeFailed}, false},
		{map[string]any{"training_allowed": true, "privacy_mode": PrivacyModeFailed}, true},
	} {
		row, err := buildAccountForCreate(&CreateAccountInput{Type: AccountTypeOAuth, Platform: PlatformOpenAI}, tc.extra)
		require.NoError(t, err)
		require.Equal(t, tc.allowed, row.Extra["training_allowed"])
		require.Equal(t, PrivacyModePending, row.Extra["privacy_mode"])
	}
	_, err := prepareTrainingForCreate(map[string]any{"training_allowed": "false"})
	require.Error(t, err)
	next := map[string]any{"email": "new", "privacy_mode": PrivacyModeTrainingOff, "training_allowed": false}
	preserveTrainingSettings(next, map[string]any{"privacy_mode": PrivacyModeTrainingOn, "training_allowed": true})
	require.Equal(t, map[string]any{"email": "new", "privacy_mode": PrivacyModeTrainingOn, "training_allowed": true}, next)
}

func TestOpenAITrainingManualAndRefresh(t *testing.T) {
	ctx := context.Background()
	requests := make(chan string, 8)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "PATCH" || r.URL.Query().Get("feature") != "training_allowed" || r.Header.Get("Authorization") != "Bearer mock-access" {
			http.Error(w, "unexpected request", 400)
			return
		}
		requests <- r.URL.Query().Get("value")
		_, _ = w.Write([]byte(`{"success":true}`))
	}))
	defer srv.Close()
	repo := newTrainingTestRepo()
	factory := newQuotaRedirectingFactory(srv)
	svc := &adminServiceImpl{accountRepo: repo, privacyClientFactory: factory}
	refresh := &TokenRefreshService{accountRepo: repo, privacyClientFactory: factory}
	for _, allowed := range []bool{true, false} {
		require.NoError(t, svc.SetOpenAITraining(ctx, repo.row, allowed))
		require.Len(t, requests, 1)
		require.Equal(t, map[bool]string{true: "true", false: "false"}[allowed], <-requests)
		require.Equal(t, trainingMode(allowed), repo.row.Extra["privacy_mode"])
		require.Equal(t, allowed, repo.row.Extra["training_allowed"])
		require.Equal(t, "keep", repo.row.Extra["note"])
		refresh.ensureOpenAIPrivacy(ctx, repo.row)
		svc.EnsureOpenAIPrivacy(ctx, repo.row)
		stale := *repo.row
		stale.Extra = map[string]any{"privacy_mode": PrivacyModeFailed, "training_allowed": !allowed}
		refresh.ensureOpenAIPrivacy(ctx, &stale)
		require.Empty(t, requests)
	}
	for _, extra := range []map[string]any{nil, {"privacy_mode": PrivacyModeTrainingOff}, {"privacy_mode": PrivacyModeTrainingOn}} {
		repo.row.Extra = extra
		refresh.ensureOpenAIPrivacy(ctx, repo.row)
		svc.EnsureOpenAIPrivacy(ctx, repo.row)
		require.Empty(t, requests)
	}
	repo.row.Extra = map[string]any{"privacy_mode": PrivacyModePending, "training_allowed": true}
	require.Equal(t, PrivacyModeTrainingOn, svc.EnsureOpenAIPrivacy(ctx, repo.row))
	require.Len(t, requests, 1)
	require.Equal(t, "true", <-requests)
}

func TestOpenAITrainingFailedSyncAndRetry(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		status     int
		body, mode string
	}{
		{403, "Just a moment", PrivacyModeCFBlocked},
		{200, `{"success":false}`, PrivacyModeFailed},
		{200, `{"success":true,"value":false}`, PrivacyModeFailed},
		{200, `{"error":"denied"}`, PrivacyModeFailed},
		{200, "<html>sign in</html>", PrivacyModeFailed},
		{500, `{"success":true}`, PrivacyModeFailed},
	} {
		repo := newTrainingTestRepo()
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(tc.status)
			_, _ = w.Write([]byte(tc.body))
		}))
		svc := &adminServiceImpl{accountRepo: repo, privacyClientFactory: newQuotaRedirectingFactory(srv)}
		require.Error(t, svc.SetOpenAITraining(ctx, repo.row, true))
		srv.Close()
		require.Equal(t, true, repo.row.Extra["training_allowed"])
		require.Equal(t, tc.mode, repo.row.Extra["privacy_mode"])
		srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Query().Get("value") != "true" {
				w.WriteHeader(400)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		}))
		refresh := &TokenRefreshService{accountRepo: repo, privacyClientFactory: newQuotaRedirectingFactory(srv)}
		refresh.ensureOpenAIPrivacy(ctx, repo.row)
		srv.Close()
		require.Equal(t, PrivacyModeTrainingOn, repo.row.Extra["privacy_mode"])
	}
}

func TestOpenAITrainingPersistenceFailure(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"training_allowed":true}`))
	}))
	defer srv.Close()
	for _, failAt := range []int{1, 2} {
		repo := newTrainingTestRepo()
		repo.failAt = failAt
		svc := &adminServiceImpl{accountRepo: repo, privacyClientFactory: newQuotaRedirectingFactory(srv)}
		require.Error(t, svc.SetOpenAITraining(context.Background(), repo.row, true))
		require.Equal(t, failAt, repo.writes)
		require.NotEqual(t, PrivacyModeTrainingOn, repo.row.Extra["privacy_mode"])
	}
}

func TestOpenAITrainingEnrichmentReadOnly(t *testing.T) {
	methods := make(chan string, 8)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		methods <- r.Method
		_, _ = w.Write([]byte("{}"))
	}))
	defer srv.Close()
	svc := &OpenAIOAuthService{privacyClientFactory: newQuotaRedirectingFactory(srv)}
	svc.enrichTokenInfo(context.Background(), &OpenAITokenInfo{AccessToken: "mock-access"}, "")
	close(methods)
	require.NotEmpty(t, methods)
	for method := range methods {
		require.Equal(t, http.MethodGet, method)
	}
}

type globalTrainingTestRepo struct{ *trainingTestRepo }

func (r globalTrainingTestRepo) PendingTrainingIDs(context.Context) ([]int64, error) {
	return []int64{r.row.ID}, nil
}

func TestLiteTrainingQueueUsesCurrentChoiceAndSkipsHandledRows(t *testing.T) {
	repo := globalTrainingTestRepo{newTrainingTestRepo()}
	repo.row.Extra = map[string]any{"training_allowed": false, "privacy_mode": PrivacyModePending}
	svc := &adminServiceImpl{accountRepo: repo}
	require.Error(t, svc.SetOpenAITraining(t.Context(), repo.row, true))
	require.Zero(t, repo.writes)
	requests := make(chan string, 4)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests <- r.URL.Query().Get("value")
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()
	run := func() {
		t.Helper()
		_, err := syncCurrentTraining(t.Context(), repo, nil, newQuotaRedirectingFactory(srv), repo.row.ID, nil, true)
		require.NoError(t, err)
	}
	run()
	require.Len(t, requests, 1)
	require.Equal(t, "false", <-requests)
	require.Equal(t, PrivacyModeTrainingOff, repo.row.Extra["privacy_mode"])
	run()
	repo.row.Extra["privacy_mode"] = PrivacyModeFailed
	run()
	require.Empty(t, requests)
	require.Equal(t, 1, repo.writes)
	repo.row.Extra = map[string]any{"training_allowed": true, "privacy_mode": PrivacyModePending}
	run()
	require.Len(t, requests, 1)
	require.Equal(t, "true", <-requests)
	require.Equal(t, PrivacyModeTrainingOn, repo.row.Extra["privacy_mode"])
}
