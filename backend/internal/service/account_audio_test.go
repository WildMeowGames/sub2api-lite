package service

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/klauspost/compress/zstd"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestLiteAudioVerdicts(t *testing.T) {
	const rejection = `{"error":{"message":"Audio input is not supported by this model."}}`
	const failure = "data: {\"type\":\"error\",\"message\":\"Audio input is not supported by this model.\"}\n\n"
	const success = "data: {\"type\":\"response.completed\",\"response\":{\"status\":\"completed\"}}\n\n"
	for _, tc := range []struct {
		status     int
		body, want string
	}{
		{400, rejection, AudioDegraded}, {422, rejection, AudioDegraded}, {429, rejection, AudioUnknown}, {403, rejection, AudioUnknown},
		{400, `{"error":{"message":"invalid audio data"}}`, AudioUnknown}, {200, success, AudioHealthy}, {200, failure, AudioDegraded},
		{200, failure[:len(failure)-1], AudioUnknown}, {200, success + failure, AudioUnknown}, {200, "data: [DONE]\n\n", AudioUnknown},
		{200, `{"status":"completed","model":"different"}`, AudioUnknown}, {200, `{"status":"completed","text":"Audio input is not supported by this model."}`, AudioHealthy},
	} {
		if result := classifyAudio(tc.status, []byte(tc.body)); result.Verdict != tc.want {
			t.Errorf("%d %q: %s, want %s", tc.status, tc.body, result.Verdict, tc.want)
		}
	}
}

func TestLiteAccountOverview(t *testing.T) {
	now := time.Now()
	a := &Account{Platform: PlatformOpenAI, Type: AccountTypeOAuth, Status: StatusActive, Schedulable: true, Extra: map[string]any{}}
	expect := func(state string, testable bool) {
		t.Helper()
		row := AccountOverviewAt(a, now)
		if row.Category != state || row.Testable != testable {
			t.Fatalf("want %s, testable=%t, got %+v", state, testable, row)
		}
	}
	expect("unconfirmed", true)
	a.Extra["codex_5h_used_percent"] = 50
	a.Extra["codex_7d_used_percent"] = 0
	expect("available", true)
	a.Schedulable = false
	expect("paused", true)
	a.Extra["codex_5h_used_percent"] = 100
	a.Extra["codex_7d_used_percent"] = 100
	expect("paused", false)
	a.Schedulable = true
	expect("exhausted_5h", false)
	row := AccountOverviewAt(a, now)
	if !row.Matches("exhausted_5h") || !row.Matches("exhausted_7d") || row.Matches("available") || row.Matches("restricted") {
		t.Fatal("unexpected quota filter")
	}
	a.Extra["codex_5h_reset_at"] = now.Add(-time.Minute).Format(time.RFC3339)
	expect("exhausted_7d", false)
	if AccountOverviewAt(a, now).Matches("exhausted_5h") {
		t.Fatal("reset window still exhausted")
	}
	a.Extra["codex_7d_reset_at"] = now.Add(-time.Minute).Format(time.RFC3339)
	expect("available", true)
	future := now.Add(time.Minute)
	for _, field := range []**time.Time{&a.RateLimitResetAt, &a.OverloadUntil, &a.TempUnschedulableUntil} {
		*field = &future
		expect("restricted", false)
		*field = nil
	}
	expired := now.Add(-time.Minute)
	a.ExpiresAt = &expired
	expect("restricted", false)
	a.Status = StatusError
	expect("abnormal", false)
}

func TestLiteDegradedPauseCategory(t *testing.T) {
	now := time.Now()
	if !IsOverviewCategory(AudioDegraded) {
		t.Fatal("degraded must be a list filter")
	}
	a := &Account{Platform: PlatformOpenAI, Type: AccountTypeOAuth, Status: StatusActive}
	row := AccountOverviewAt(a, now)
	row.SetDisableInfo(&now, "manual")
	if !row.Matches("paused") || row.Matches(AudioDegraded) {
		t.Fatal("manual pause was classified as degraded")
	}
	row.SetDisableInfo(&now, AudioDegraded)
	if !row.Matches(AudioDegraded) || row.Matches("paused") || row.Schedulable || !row.Testable || row.DisabledAt != &now {
		t.Fatalf("unexpected degraded pause: %+v", row)
	}
	for _, category := range []string{"abnormal", "verification", "deleted"} {
		issue := AccountOverview{Category: category}
		issue.SetDisableInfo(&now, AudioDegraded)
		if issue.Category != category {
			t.Fatalf("lost access issue %q", category)
		}
	}
	a.Schedulable = true
	resumed := AccountOverviewAt(a, now)
	resumed.Audio = &AudioResult{Verdict: AudioDegraded}
	resumed.SetDisableInfo(nil, "")
	if resumed.Matches(AudioDegraded) || resumed.Matches("paused") {
		t.Fatal("historical result overrode a manual resume")
	}
}

type liteAudioProbeRepo struct {
	AccountRepository
	AccountAudioRepository
	row *Account
}

func (r *liteAudioProbeRepo) GetByID(context.Context, int64) (*Account, error) {
	return r.row, nil
}

func (*liteAudioProbeRepo) AudioScanCurrent(context.Context, AudioScan) (bool, error) {
	return true, nil
}

func (*liteAudioProbeRepo) SaveAudioResult(context.Context, *Account, AudioResult, *AudioScan, string) (bool, error) {
	return true, nil
}

func TestLiteAudioFreshSessionAndIndependentSlot(t *testing.T) {
	repo := &liteAudioProbeRepo{row: &Account{
		ID: 12, Platform: PlatformOpenAI, Type: AccountTypeOAuth, Status: StatusActive, Schedulable: true,
		Concurrency: 1, Extra: map[string]any{ConcurrencyModeKey: "fixed"},
		Credentials: map[string]any{"access_token": "test-only"},
	}}
	// The only business slot is full. Any attempt to acquire it is counted and rejected.
	slots := &upstreamCostTrackingConcurrencyCache{rejectAcquire: true}
	upstream := &httpUpstreamRecorder{}
	svc := &AccountTestService{
		accountRepo: repo, httpUpstream: upstream,
		openaiGatewayService: &OpenAIGatewayService{concurrencyService: NewConcurrencyService(slots)},
	}
	decoder, err := zstd.NewReader(nil)
	require.NoError(t, err)
	defer decoder.Close()
	for _, scan := range []*AudioScan{nil, {IntervalMinutes: 2}} {
		upstream.resp = &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader("data: {\"type\":\"response.completed\",\"response\":{\"status\":\"completed\"}}\n\n"))}
		result, err := svc.CheckAudio(t.Context(), repo.row.ID, scan)
		require.NoError(t, err)
		require.Equal(t, AudioHealthy, result.Verdict)
		require.Equal(t, scan != nil, result.Automatic)
		req, wire := upstream.lastReq, upstream.lastBody
		require.Equal(t, "zstd", req.Header.Get("Content-Encoding"))
		require.Equal(t, "application/json", req.Header.Get("Content-Type"))
		require.Equal(t, int64(len(wire)), req.ContentLength)
		require.Less(t, len(wire), 512)
		raw, err := decoder.DecodeAll(wire, nil)
		require.NoError(t, err)
		require.Equal(t, openAICodexAudioProbeBody, string(raw))
		t.Logf("automatic=%t, request body %d B -> %d B (zstd)", result.Automatic, len(raw), len(wire))
		body := gjson.ParseBytes(raw)
		require.False(t, body.Get("previous_response_id").Exists())
		require.False(t, body.Get("conversation").Exists())
		require.Equal(t, gjson.False, body.Get("store").Type)
		require.Len(t, body.Get("input").Array(), 1)
		require.Equal(t, "user", body.Get("input.0.role").String())
		require.Equal(t, "input_audio", body.Get("input.0.content.1.type").String())
	}
	require.Zero(t, slots.totalAcquires())
	require.Len(t, upstream.requests, 2)
	for _, header := range []string{"session_id", "X-Codex-Window-ID"} {
		first, second := upstream.requests[0].Header.Get(header), upstream.requests[1].Header.Get(header)
		require.NotEmpty(t, first)
		require.NotEmpty(t, second)
		require.NotEqual(t, first, second)
	}
	svc.audioChecks.Store(repo.row.ID, true)
	_, err = svc.CheckAudio(t.Context(), repo.row.ID, nil)
	require.ErrorContains(t, err, "AUDIO_BUSY")
	require.Len(t, upstream.requests, 2)
}

func TestLiteAudioZstdRejectionDoesNotRetryOrDegrade(t *testing.T) {
	repo := &liteAudioProbeRepo{row: &Account{
		ID: 12, Platform: PlatformOpenAI, Type: AccountTypeOAuth, Status: StatusActive, Schedulable: true,
		Extra:       map[string]any{"codex_request_compression": false},
		Credentials: map[string]any{"access_token": "test-only"},
	}}
	for _, status := range []int{http.StatusBadRequest, http.StatusUnsupportedMediaType, http.StatusUnprocessableEntity} {
		upstream := &httpUpstreamRecorder{resp: &http.Response{
			StatusCode: status, Body: io.NopCloser(strings.NewReader(`{"error":{"message":"Unsupported content encoding: zstd"}}`)),
		}}
		svc := &AccountTestService{
			accountRepo: repo, httpUpstream: upstream, openaiGatewayService: &OpenAIGatewayService{},
		}
		result, err := svc.CheckAudio(t.Context(), repo.row.ID, nil)
		require.NoError(t, err)
		require.Len(t, upstream.requests, 1)
		require.Equal(t, "zstd", upstream.lastReq.Header.Get("Content-Encoding"))
		require.Equal(t, status, result.HTTPStatus)
		require.Equal(t, AudioUnknown, result.Verdict)
		require.Equal(t, "upstream", result.Reason)
	}
}
