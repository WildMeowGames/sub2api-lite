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
	for _, route := range r.Routes() {
		paths[route.Path] = true
	}
	for _, path := range []string{"/keys", "/usage", "/admin/dashboard/stats", "/admin/accounts", "/admin/groups", "/admin/proxies"} {
		require.True(t, paths["/api/v1"+path], path)
	}
	for _, path := range []string{"/admin/channels", "/admin/channels/model-pricing", "/channels/available", "/admin/channel-monitors", "/admin/channel-monitor-templates", "/admin/channel-monitor-v2/config", "/admin/channel-monitor-v2/snapshot", "/auth/login", "/auth/register", "/user/profile", "/user/password", "/admin/subscriptions/bulk-action", "/admin/users", "/admin/payment/orders", "/admin/redeem-codes", "/admin/ops/user-concurrency", "/admin/settings/admin-api-keys", "/admin/risk-control/users/:user_id/unban"} {
		require.False(t, paths["/api/v1"+path], path)
	}
}
