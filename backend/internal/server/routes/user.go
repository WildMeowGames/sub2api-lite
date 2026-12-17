package routes

import (
	"github.com/Wei-Shaw/sub2api/internal/handler"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"

	"github.com/gin-gonic/gin"
)

// RegisterPersonalRoutes exposes only keys and usage owned by this workspace.
func RegisterPersonalRoutes(v1 *gin.RouterGroup, h *handler.Handlers, owner middleware.AdminAuthMiddleware,
	auditLog middleware.AuditLogMiddleware, panelRateLimiter *middleware.PanelRateLimiter) {
	authenticated := v1.Group("", gin.HandlerFunc(owner), panelRateLimiter.Global(), gin.HandlerFunc(auditLog))
	authenticated.GET("/user/api-keys/:id/usage/daily", panelRateLimiter.Heavy(), h.Usage.GetMyAPIKeyDailyUsage)
	// API Key管理
	keys := authenticated.Group("/keys")
	{
		keys.GET("", h.APIKey.List)
		keys.GET("/:id", h.APIKey.GetByID)
		keys.POST("", h.APIKey.Create)
		keys.PUT("/:id", h.APIKey.Update)
		keys.DELETE("/:id", h.APIKey.Delete)
	}
	// 可用分组
	groups := authenticated.Group("/groups")
	{
		groups.GET("/available", h.APIKey.GetAvailableGroups)
	}
	// 可用渠道
	channels := authenticated.Group("/channels")
	{
		channels.GET("/available", h.AvailableChannel.List)
	}
	// 使用记录（聚合统计属重查询，叠加更严格的按用户限流）
	usage := authenticated.Group("/usage")
	usage.Use(panelRateLimiter.Heavy())
	{
		usage.GET("", h.Usage.List)
		usage.GET("/errors", h.Usage.ListErrors)
		usage.GET("/errors/:id", h.Usage.GetErrorDetail)
		usage.GET("/:id", h.Usage.GetByID)
		usage.GET("/stats", h.Usage.Stats)
		// User dashboard endpoints
		usage.GET("/dashboard/stats", h.Usage.DashboardStats)
		usage.GET("/dashboard/trend", h.Usage.DashboardTrend)
		usage.GET("/dashboard/models", h.Usage.DashboardModels)
		usage.GET("/dashboard/snapshot-v2", h.Usage.DashboardSnapshotV2)
		usage.POST("/dashboard/api-keys-usage", h.Usage.DashboardAPIKeysUsage)
	}
}
