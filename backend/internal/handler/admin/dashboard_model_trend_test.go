package admin

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/usagestats"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type modelTrendProbe struct {
	service.UsageLogRepository
	windows []time.Duration
}

func (p *modelTrendProbe) GetUsageTrendWithUsageFilters(_ context.Context, start, end time.Time, _ string, filters usagestats.UsageLogFilters) ([]usagestats.TrendDataPoint, error) {
	p.windows = append(p.windows, end.Sub(start))
	if filters.TrendByModel {
		return []usagestats.TrendDataPoint{{Model: "model-a", TotalTokens: 12}, {Model: "model-b", TotalTokens: 4}}, nil
	}
	return []usagestats.TrendDataPoint{{TotalTokens: 16}}, nil
}

func TestDashboardSnapshotModelTrendCache(t *testing.T) {
	resetDashboardReadCachesForTest()
	t.Cleanup(resetDashboardReadCachesForTest)
	repo := &modelTrendProbe{}
	h := NewDashboardHandler(service.NewDashboardService(repo, nil, nil, nil), nil)
	router := gin.New()
	router.GET("/snapshot", h.GetSnapshotV2)
	get := func(params string) string {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/snapshot?include_stats=false&include_model_stats=false&start_date=2026-02-01&end_date=2026-02-02&timezone=UTC"+params, nil)
		router.ServeHTTP(rec, req)
		require.Equal(t, http.StatusOK, rec.Code)
		return rec.Body.String()
	}
	require.NotContains(t, get(""), `"model":`)
	grouped := get("&trend_by_model=true")
	require.Contains(t, grouped, `"model":"model-a"`)
	require.Contains(t, grouped, `"model":"model-b"`)
	require.Equal(t, grouped, get("&trend_by_model=true"))
	require.Contains(t, get("&trend_by_model=true&period=last24h"), `"model":"model-a"`)
	require.Equal(t, []time.Duration{48 * time.Hour, 48 * time.Hour, 24 * time.Hour}, repo.windows)
}
