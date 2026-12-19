package routes

import (
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/handler"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestPersonalRouteSurface(t *testing.T) {
	r := gin.New()
	api := r.Group("/api/v1", middleware.LocalConsole())
	h := &handler.Handlers{Admin: &handler.AdminHandlers{}}
	next := func(c *gin.Context) { c.Next() }
	RegisterAdminRoutes(api, h, next, next, nil)
	RegisterPersonalRoutes(api, h, next, next, nil)
	paths := map[string]bool{}
	endpoints := map[string]bool{}
	for _, route := range r.Routes() {
		paths[route.Path] = true
		endpoints[route.Method+" "+route.Path] = true
	}
	for _, path := range []string{
		"/access", "/proxy", "/usage", "/activity", "/procurement/analysis",
		"/admin/dashboard/stats", "/admin/accounts", "/admin/accounts/training-settings",
		"/admin/accounts/automation-settings",
	} {
		require.True(t, endpoints["GET /api/v1"+path], path)
	}
	for _, endpoint := range []string{
		"POST /api/v1/admin/accounts/live-concurrency",
		"POST /api/v1/admin/accounts/usage/batch",
		"POST /api/v1/admin/accounts/today-stats/batch",
		"PUT /api/v1/admin/accounts/training-settings",
		"PUT /api/v1/admin/accounts/automation-settings",
	} {
		require.True(t, endpoints[endpoint], endpoint)
	}
	for _, path := range []string{"/keys", "/admin/groups", "/admin/proxies"} {
		require.False(t, paths["/api/v1"+path], path)
	}
	for _, path := range []string{"/admin/channels", "/admin/channels/model-pricing", "/channels/available", "/admin/channel-monitors", "/admin/channel-monitor-templates", "/admin/channel-monitor-v2/config", "/admin/channel-monitor-v2/snapshot", "/auth/login", "/auth/register", "/user/profile", "/user/password", "/admin/subscriptions/bulk-action", "/admin/users", "/admin/payment/orders", "/admin/redeem-codes", "/admin/ops/user-concurrency", "/admin/settings/admin-api-keys", "/admin/risk-control/users/:user_id/unban"} {
		require.False(t, paths["/api/v1"+path], path)
	}
}
