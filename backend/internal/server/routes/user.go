package routes

import (
	"github.com/Wei-Shaw/sub2api/internal/handler"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"

	"github.com/gin-gonic/gin"
)

// RegisterPersonalRoutes exposes the local workspace tools.
func RegisterPersonalRoutes(v1 *gin.RouterGroup, h *handler.Handlers, owner middleware.AdminAuthMiddleware,
	auditLog middleware.AuditLogMiddleware, panelRateLimiter *middleware.PanelRateLimiter) {
	authenticated := v1.Group("", gin.HandlerFunc(owner), panelRateLimiter.Global(), gin.HandlerFunc(auditLog))
	authenticated.GET("/activity", h.Workspace.Activity)
	authenticated.POST("/activity/observations", h.Workspace.ClientObservation)
	authenticated.GET("/account-review/:id", h.Workspace.TrackOperation("analysis", "review"), h.Workspace.AccountReview)
	authenticated.GET("/access", h.Workspace.Access)
	authenticated.POST("/access/copy", h.Workspace.CopyKey)
	authenticated.POST("/access/reset", h.Workspace.ResetKey)
	authenticated.GET("/procurement/books", h.Workspace.Books)
	authenticated.POST("/procurement/cashier", h.Workspace.OpenCashier)
	authenticated.POST("/procurement/cashier/:id", h.Workspace.ResumeCashier)
	authenticated.POST("/procurement/cashier/:id/result", h.Workspace.CheckCashier)
	authenticated.GET("/procurement/results/:request", h.Workspace.BookResult)
	authenticated.GET("/procurement/analysis", h.Workspace.TrackOperation("analysis", "compare"), h.Workspace.Analysis)
	authenticated.POST("/procurement/actions/:action", h.Workspace.BookCommand)
	authenticated.POST("/procurement/vouchers/:cash", h.Workspace.TrackOperation("finance", "upload_voucher"), h.Workspace.UploadVoucher)
	authenticated.POST("/procurement/voucher-pack", h.Workspace.TrackOperation("finance", "voucher_pack"), h.Workspace.VoucherPack)
	authenticated.GET("/procurement/offers", h.Workspace.ProcurementOffers)
	authenticated.GET("/procurement/trend", h.Workspace.ProcurementTrend)
	authenticated.GET("/procurement/limits", h.Workspace.ProcurementLimits)
	authenticated.POST("/procurement/profile/read", h.Workspace.ReadPurchaseProfile)
	authenticated.PUT("/procurement/profile", h.Workspace.TrackOperation("purchase", "save_profile"), h.Workspace.SavePurchaseProfile)
	authenticated.GET("/proxy", h.Workspace.GetProxy)
	authenticated.PUT("/proxy", h.Workspace.SetProxy)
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
	}
}
