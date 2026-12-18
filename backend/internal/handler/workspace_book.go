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
	"strings"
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

// The UI can create a local draft and hand off to the shop. Only a separate
// reconciliation with an order and transaction number creates a payment.
func (h *WorkspaceHandler) OrderQuote(c *gin.Context, p map[string]any) error {
	link, _ := p["url"].(string)
	if link == "" {
		p["platform"] = "manual"
		return nil
	}
	if !goods16688.MatchString(link) && !goodsWZYP.MatchString(link) {
		return errors.New("不支持的商品链接，可无链接手动记账")
	}
	product := "chatgpt-plus"
	if p["product"] == "phone" {
		product = "openai-phone-verification"
	} else if p["product"] != "account" {
		return errors.New("商品类型有误")
	}
	if h.offers == nil {
		return errors.New("报价服务不可用")
	}
	offset, _ := p["offset"].(float64)
	if offset < 0 || offset > procurementMaxOffset || int(offset)%procurementPageSize != 0 {
		return errors.New("无效的报价页面")
	}
	page, err := h.offers.load(c.Request.Context(), product, int(offset), false)
	if err != nil || page.Degraded {
		return errors.New("暂时无法核对报价，请刷新后重试")
	}
	for _, v := range page.Offers {
		if v.URL != link || v.SourceID != p["source_id"] || v.ID != p["offer_id"] {
			continue
		}
		qty, _ := p["quantity"].(float64)
		if v.Price == nil || math.Round(*v.Price*100) != p["unit_price"] || v.Currency != p["currency"] || v.Status == "out_of_stock" || v.EffectiveStatus == "sold_out" ||
			(v.StockCount != nil && qty > float64(*v.StockCount)) || (v.MinOrderQuantity != nil && qty < float64(*v.MinOrderQuantity)) {
			return errors.New("报价或可购数量有变化，请刷新后重新确认")
		}
		p["shop"] = strings.TrimSpace(v.SourceStoreName)
		if p["shop"] == "" {
			p["shop"] = v.SourceName
		}
		p["title"] = v.SourceTitle
		p["platform"] = "wzyp"
		if goods16688.MatchString(link) {
			p["platform"] = "16688"
		}
		return nil
	}
	return errors.New("原报价已更新，请刷新后重新确认")
}

func (h *WorkspaceHandler) BookCommand(c *gin.Context) {
	middleware.SkipAudit(c)
	repo := h.ledger(c)
	if repo == nil {
		return
	}
	op := c.Param("action")
	var input struct {
		Request string         `json:"request"`
		Data    map[string]any `json:"data"`
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 1024*1024)
	if c.ShouldBindJSON(&input) != nil || input.Data == nil || uuid.Validate(input.Request) != nil {
		response.BadRequest(c, "请求编号或内容有误")
		return
	}
	if op == "order" {
		if err := h.OrderQuote(c, input.Data); err != nil {
			response.BadRequest(c, err.Error())
			return
		}
	}
	raw, err := json.Marshal(input.Data)
	if err != nil {
		response.BadRequest(c, "请核对提交内容")
		return
	}
	id, err := repo.BookCommand(c.Request.Context(), input.Request, op, raw)
	if err != nil {
		var userErr service.BookError
		if errors.As(err, &userErr) {
			response.BadRequest(c, userErr.Error())
			return
		}
		response.InternalError(c, "登记失败，请刷新核对原记录")
		return
	}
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
