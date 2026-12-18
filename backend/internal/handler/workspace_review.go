package handler

import (
	"context"
	"encoding/json"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/gin-gonic/gin"
	"strconv"
)

func (h *WorkspaceHandler) AccountReview(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	event, e := strconv.ParseInt(c.DefaultQuery("event", "0"), 10, 64)
	if err != nil || e != nil || id < 1 || event < -1 {
		response.BadRequest(c, "无效的账号或检测记录")
		return
	}
	repo, ok := h.repo.(interface {
		AccountReview(context.Context, int64, int64) (json.RawMessage, error)
	})
	if !ok {
		response.InternalError(c, "账号回看不可用")
		return
	}
	data, err := repo.AccountReview(c.Request.Context(), id, event)
	if err != nil {
		response.InternalError(c, "暂时无法读取账号记录")
		return
	}
	response.Success(c, data)
}
