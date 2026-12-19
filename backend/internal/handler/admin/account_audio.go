package admin

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

func (h *AccountHandler) Overview(c *gin.Context) {
	repo, err := h.accountTestService.AudioRepository()
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	search := strings.TrimSpace(c.Query("search"))
	if len(search) > 100 {
		search = search[:100]
	}
	result, err := repo.AccountOverview(c.Request.Context(), c.Query("type"), search, strings.TrimSpace(c.Query("privacy_mode")))
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	if c.Query("include_access_stock") == "1" {
		stock := json.RawMessage("[]")
		if reader, ok := repo.(interface {
			AccessInventory(context.Context) (json.RawMessage, error)
		}); ok {
			stock, err = reader.AccessInventory(c.Request.Context())
			if err != nil {
				response.ErrorFrom(c, err)
				return
			}
		}
		response.Success(c, gin.H{"rows": result, "access_stock": stock})
		return
	}
	response.Success(c, result)
}

func (h *AccountHandler) AudioSettings(c *gin.Context) {
	repo, err := h.accountTestService.AudioRepository()
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	settings, err := repo.AudioSettings(c.Request.Context())
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, settings)
}

func (h *AccountHandler) AutomationSettings(c *gin.Context) {
	repo, err := h.accountTestService.AudioRepository()
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	settings, err := repo.AutomationSettings(c.Request.Context())
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, settings)
}

func (h *AccountHandler) SetAutomationSettings(c *gin.Context) {
	var input struct {
		PauseOnDegraded    *bool `json:"pause_on_degraded" binding:"required"`
		AutoReloginEnabled *bool `json:"auto_relogin_enabled" binding:"required"`
	}
	if c.ShouldBindJSON(&input) != nil {
		response.BadRequest(c, "请设置降智停调和异常自动补登开关")
		return
	}
	repo, err := h.accountTestService.AudioRepository()
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	settings, err := repo.SetAutomationSettings(c.Request.Context(), service.AccountAutomationSettings{
		PauseOnDegraded: *input.PauseOnDegraded, AutoReloginEnabled: *input.AutoReloginEnabled,
	})
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, settings)
}

func (h *AccountHandler) SetAudioSettings(c *gin.Context) {
	var input struct {
		Enabled  *bool `json:"enabled" binding:"required"`
		Interval int   `json:"interval_minutes" binding:"min=1,max=1440"`
	}
	if c.ShouldBindJSON(&input) != nil {
		response.BadRequest(c, "检测间隔须为 1 到 1440 分钟的整数")
		return
	}
	repo, err := h.accountTestService.AudioRepository()
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	settings, err := repo.SetAudioSettings(c.Request.Context(), *input.Enabled, input.Interval)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, settings)
}

func (h *AccountHandler) AudioProbe(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		response.BadRequest(c, "Invalid account ID")
		return
	}
	result, err := h.accountTestService.CheckAudio(c.Request.Context(), id, nil)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, result)
}
