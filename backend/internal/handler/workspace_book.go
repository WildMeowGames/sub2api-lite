package handler

import (
	"archive/zip"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"io"
	"math"
	"net/http"
	"strconv"
	"time"
)

func (h *WorkspaceHandler) ledger(c *gin.Context) service.LiteLedger {
	c.Header("Cache-Control", "no-store")
	repo, ok := h.repo.(service.LiteLedger)
	if !ok {
		response.InternalError(c, "本地账本不可用")
		return nil
	}
	return repo
}
func (h *WorkspaceHandler) Books(c *gin.Context) {
	repo := h.ledger(c)
	if repo == nil {
		return
	}
	data, err := repo.Books(c.Request.Context())
	if err != nil {
		response.InternalError(c, "无法读取采购记录")
		return
	}
	response.Success(c, data)
}

func (h *WorkspaceHandler) BookResult(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	action := c.Query("action")
	request, err := uuid.Parse(c.Param("request"))
	job, _ := strconv.ParseInt(c.Query("job"), 10, 64)
	if err != nil || request == uuid.Nil || (action == "create_account" && job <= 0) ||
		(action != "create_account" && service.LiteActionScope(action) == "") {
		response.BadRequest(c, "请核对操作编号和类型")
		return
	}
	reader, ok := h.repo.(service.LiteWriteReader)
	if !ok {
		response.InternalError(c, "采购记录不可用")
		return
	}
	result, err := reader.LookupLiteWrite(c.Request.Context(), request.String(), action, job)
	if err != nil {
		response.InternalError(c, "暂时无法核对保存结果")
		return
	}
	response.Success(c, result)
}

func (h *WorkspaceHandler) BookCommand(c *gin.Context) {
	middleware.SkipAudit(c)
	repo := h.ledger(c)
	if repo == nil {
		return
	}
	op := c.Param("action")
	start := time.Now()
	event := service.LiteActivity{Trace: uuid.NewString(), Scope: service.LiteActionScope(op), Step: op, Outcome: "failed", Reason: "invalid_input"}
	if event.Scope == "" {
		event.Scope = "purchase"
		event.Step = "unknown_action"
	}
	defer func() {
		if event.Outcome == "ok" {
			return
		} // The transaction already recorded its own success.
		event.Info.Status = c.Writer.Status()
		event.Info.DurationMS = time.Since(start).Milliseconds()
		service.RecordLiteActivity(h.repo, event)
	}()
	c.Header("X-Lite-Trace", event.Trace)
	var input struct {
		Request string         `json:"request"`
		Data    map[string]any `json:"data"`
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 1024*1024)
	if c.ShouldBindJSON(&input) != nil || input.Data == nil || uuid.Validate(input.Request) != nil {
		response.BadRequest(c, "请求编号或内容有误")
		return
	}
	event.Trace = uuid.MustParse(input.Request).String()
	c.Header("X-Lite-Trace", event.Trace)
	number := func(k string) int64 {
		v, _ := input.Data[k].(float64)
		if v > 0 && v <= 9007199254740991 && v == math.Trunc(v) {
			return int64(v)
		}
		return 0
	}
	event.OrderID, event.AccountID, event.JobID = number("order_id"), number("account_id"), number("job_id")
	event.Info = service.LiteActivityInfo{Quantity: number("quantity"), UnitID: number("unit_id"), CashID: number("cash_id"), ClaimID: number("claim_id"), HoldID: number("hold_id")}
	for key, target := range map[string]**int64{"expected_delivered": &event.Info.Expected, "delivered": &event.Info.Delivered} {
		if value, ok := input.Data[key].(float64); ok && value >= 0 && value <= 10000 && value == math.Trunc(value) {
			n := int64(value)
			*target = &n
		}
	}
	if event.Step == "unknown_action" {
		response.BadRequest(c, "未知操作")
		return
	}
	if (op == "delete_purchase" || op == "restore_purchase" || op == "purge_purchase") && event.OrderID == 0 {
		response.BadRequest(c, "请选择采购记录")
		return
	}
	if op == "record_purchase" {
		data, err := h.preparePurchase(input.Data)
		if err != nil {
			event.Reason = err.Error()
			response.BadRequest(c, err.Error())
			return
		}
		input.Data = data
	}
	raw, err := json.Marshal(input.Data)
	if err != nil {
		response.BadRequest(c, "请核对提交内容")
		return
	}
	id, err := repo.BookCommand(c.Request.Context(), input.Request, op, raw)
	if err != nil {
		var userErr service.BookError
		event.Failure(err, "storage")
		if errors.As(err, &userErr) {
			event.Reason = userErr.Error()
			response.BadRequest(c, userErr.Error())
			return
		}
		response.InternalError(c, "登记失败，请刷新核对原记录")
		return
	}
	event.Outcome = "ok"
	response.Success(c, gin.H{"id": id})
}

const voucherLimit = 8 * 1024 * 1024

func (h *WorkspaceHandler) UploadVoucher(c *gin.Context) {
	middleware.SkipAudit(c)
	repo := h.ledger(c)
	if repo == nil {
		return
	}
	id, _ := strconv.ParseInt(c.Param("cash"), 10, 64)
	raw, err := io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, voucherLimit))
	if err != nil || len(raw) == 0 || id < 1 {
		response.BadRequest(c, "请选择不超过 8 MiB 的凭证")
		return
	}
	mime := http.DetectContentType(raw)
	if mime != "image/png" && mime != "image/jpeg" && mime != "application/pdf" {
		response.BadRequest(c, "凭证需为 PNG、JPG 或 PDF")
		return
	}
	if repo.AddVoucher(c.Request.Context(), id, mime, raw) != nil {
		response.BadRequest(c, "凭证保存失败，请核对流水")
		return
	}
	response.Success(c, true)
}
func (h *WorkspaceHandler) VoucherPack(c *gin.Context) {
	repo := h.ledger(c)
	if repo == nil {
		return
	}
	var input struct {
		IDs []int64 `json:"ids"`
	}
	if c.ShouldBindJSON(&input) != nil || len(input.IDs) == 0 || len(input.IDs) > 1000 {
		response.BadRequest(c, "请选择 1 到 1000 份凭证")
		return
	}
	c.Header("Content-Disposition", "attachment; filename=vouchers.zip")
	c.Header("Content-Type", "application/zip")
	archive := zip.NewWriter(c.Writer)
	seen := make(map[int64]bool)
	for _, id := range input.IDs {
		if seen[id] {
			continue
		}
		seen[id] = true
		mime, raw, err := repo.Voucher(c.Request.Context(), id)
		if err != nil {
			if !c.Writer.Written() {
				response.NotFound(c, "无法读取凭证")
			}
			return
		}
		ext := map[string]string{"application/pdf": "pdf", "image/jpeg": "jpg", "image/png": "png"}[mime]
		f, err := archive.CreateHeader(&zip.FileHeader{Name: fmt.Sprintf("voucher-%d.%s", id, ext), Method: zip.Store})
		if err != nil {
			return
		}
		if _, err = f.Write(raw); err != nil {
			return
		}
	}
	_ = archive.Close()
}
