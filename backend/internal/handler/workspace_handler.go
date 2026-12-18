package handler

import (
	"context"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

type WorkspaceHandler struct {
	keys     *service.APIKeyService
	repo     service.PersonalRepository
	offers   *procurementFeed
	settings service.SettingRepository
	cipher   service.SecretEncryptor
}

func NewWorkspaceHandler(keys *service.APIKeyService, repo service.PersonalRepository, settings service.SettingRepository, cipher service.SecretEncryptor) *WorkspaceHandler {
	offers := newProcurementFeed()
	if offers != nil {
		offers.journal, _ = repo.(service.LiteActivityWriter)
		offers.checkpoints, _ = repo.(service.LiteMarketStore)
		offers.restoreLookups()
	}
	h := &WorkspaceHandler{keys: keys, repo: repo, offers: offers, settings: settings, cipher: cipher}
	if offers != nil && cipher != nil {
		go h.watchCashiers(0)
	}
	return h
}

func (h *WorkspaceHandler) key(c *gin.Context) (int64, string, bool) {
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "Local workspace unavailable")
		return 0, "", false
	}
	key, err := h.repo.Key(c.Request.Context(), subject.UserID)
	if err != nil || len(key) < 12 {
		response.InternalError(c, "API key unavailable")
		return 0, "", false
	}
	return subject.UserID, key, true
}

func maskedKey(key string) gin.H {
	return gin.H{"masked_key": "sk-••••••••••••" + key[len(key)-4:]}
}

func (h *WorkspaceHandler) Access(c *gin.Context) {
	if _, key, ok := h.key(c); ok {
		response.Success(c, maskedKey(key))
	}
}

func (h *WorkspaceHandler) CopyKey(c *gin.Context) {
	if _, key, ok := h.key(c); ok {
		response.Success(c, gin.H{"key": key})
	}
}

func (h *WorkspaceHandler) ResetKey(c *gin.Context) {
	id, old, ok := h.key(c)
	if !ok {
		return
	}
	next, err := h.keys.GenerateKey()
	if err != nil {
		response.InternalError(c, "Unable to generate key")
		return
	}
	changed, err := h.repo.ReplaceKey(c.Request.Context(), id, old, next)
	if err != nil {
		response.InternalError(c, "Unable to reset key")
		return
	}
	if !changed {
		response.Error(c, http.StatusConflict, "Key changed, refresh and try again")
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(c.Request.Context()), 5*time.Second)
	defer cancel()
	h.keys.InvalidateAuthCacheByKey(ctx, old)
	response.Success(c, maskedKey(next))
}

type workspaceProxy struct {
	Host string `json:"host"`
	Port int    `json:"port"`
}

func (h *WorkspaceHandler) GetProxy(c *gin.Context) {
	host, port, err := h.repo.Proxy(c.Request.Context())
	if err != nil {
		response.InternalError(c, "Unable to read proxy")
		return
	}
	response.Success(c, workspaceProxy{Host: host, Port: port})
}

func (h *WorkspaceHandler) SetProxy(c *gin.Context) {
	var input workspaceProxy
	if err := c.ShouldBindJSON(&input); err != nil {
		response.BadRequest(c, "Invalid proxy")
		return
	}
	input.Host = strings.TrimSpace(input.Host)
	if input.Host != "" || input.Port != 0 {
		if input.Host == "" || len(input.Host) > 255 || strings.ContainsAny(input.Host, "/\\?#@[] \r\n\t") || (strings.Contains(input.Host, ":") && net.ParseIP(input.Host) == nil) || input.Port < 1 || input.Port > 65535 {
			response.BadRequest(c, "Enter a host and a port between 1 and 65535")
			return
		}
	}
	if err := h.repo.SaveProxy(c.Request.Context(), input.Host, input.Port); err != nil {
		response.InternalError(c, "Unable to save proxy")
		return
	}
	response.Success(c, input)
}
