package admin

import (
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

func (h *AccountHandler) RefreshSettings(c *gin.Context) {
	repo, err := h.accountUsageService.RefreshRepository()
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	settings, err := repo.RefreshSettings(c.Request.Context())
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, settings)
}

func (h *AccountHandler) SetRefreshSettings(c *gin.Context) {
	var input struct {
		Enabled  *bool `json:"enabled" binding:"required"`
		Interval int   `json:"interval_minutes" binding:"min=1,max=1440"`
	}
	if c.ShouldBindJSON(&input) != nil {
		response.BadRequest(c, "刷新间隔须为 1 到 1440 分钟的整数")
		return
	}
	repo, err := h.accountUsageService.RefreshRepository()
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	settings := service.AccountRefreshSettings{Enabled: *input.Enabled, IntervalMinutes: input.Interval}
	if err := repo.SetRefreshSettings(c.Request.Context(), settings); err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, settings)
}
