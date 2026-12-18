package handler

import (
	"net/http"
	"strconv"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

func (h *WorkspaceHandler) Activity(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	r, ok := h.repo.(service.LiteActivityReader)
	if !ok {
		response.InternalError(c, "操作日志不可用")
		return
	}
	q := service.LiteActivityFilter{Scope: c.Query("scope"), Trace: c.Query("trace"), Outcome: c.Query("outcome")}
	for key, dest := range map[string]*int64{"account": &q.AccountID, "order": &q.OrderID, "job": &q.JobID, "before_id": &q.BeforeID} {
		raw := c.Query(key)
		if raw == "" {
			continue
		}
		v, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || v == 0 || key != "before_id" && v < 0 {
			response.BadRequest(c, "请输入有效的记录编号")
			return
		}
		*dest = v
	}
	for key, dest := range map[string]**time.Time{"from": &q.From, "to": &q.To, "before": &q.Before} {
		if c.Query(key) == "" {
			continue
		}
		v, err := time.Parse(time.RFC3339Nano, c.Query(key))
		if err != nil {
			response.BadRequest(c, "日志时间格式有误")
			return
		}
		*dest = &v
	}
	if (q.Before == nil) != (q.BeforeID == 0) || q.From != nil && q.To != nil && !q.From.Before(*q.To) || len(q.Trace) > 64 {
		response.BadRequest(c, "请核对日志查询范围")
		return
	}
	events, err := r.ListActivity(c.Request.Context(), q)
	if err != nil {
		response.InternalError(c, "暂时无法读取操作日志")
		return
	}
	response.Success(c, events)
}

// One outcome per user operation. Progress polling and reading the journal do
// not produce new entries. Only fixed names supplied by the router are used.
func (h *WorkspaceHandler) TrackOperation(scope, step string) gin.HandlerFunc {
	return func(c *gin.Context) {
		a := service.LiteActivity{Trace: uuid.NewString(), Scope: scope, Step: step, Outcome: "ok"}
		c.Header("X-Lite-Trace", a.Trace)
		start := time.Now()
		c.Next()
		a.Info.DurationMS = time.Since(start).Milliseconds()
		a.Info.Status = c.Writer.Status()
		if a.Info.Status >= http.StatusBadRequest {
			a.Outcome = "failed"
			a.Reason = "request_failed"
		}
		if step == "review" {
			a.AccountID, _ = strconv.ParseInt(c.Param("id"), 10, 64)
		}
		if step == "upload_voucher" {
			a.Info.CashID, _ = strconv.ParseInt(c.Param("cash"), 10, 64)
		}
		service.RecordLiteActivity(h.repo, a)
	}
}
