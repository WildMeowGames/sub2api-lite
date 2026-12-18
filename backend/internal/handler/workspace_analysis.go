package handler

import (
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/gin-gonic/gin"
	"strconv"
	"time"
)

func (h *WorkspaceHandler) Analysis(c *gin.Context) {
	r := h.ledger(c)
	if r == nil {
		return
	}
	start, es := time.Parse(time.RFC3339, c.Query("from"))
	end, ee := time.Parse(time.RFC3339, c.Query("to"))
	aid, ea := strconv.ParseInt(c.DefaultQuery("account", "0"), 10, 64)
	mid, em := strconv.ParseInt(c.DefaultQuery("merchant", "0"), 10, 64)
	bid, eb := strconv.ParseInt(c.DefaultQuery("batch", "0"), 10, 64)
	if es != nil || ee != nil || ea != nil || em != nil || eb != nil || !start.Before(end) || end.Sub(start) > 93*24*time.Hour {
		response.BadRequest(c, "请选择 93 天以内的有效时间范围")
		return
	}
	data, err := r.Analysis(c.Request.Context(), start, end, aid, mid, bid)
	if err != nil {
		response.InternalError(c, "分析读取失败")
		return
	}
	response.Success(c, data)
}
