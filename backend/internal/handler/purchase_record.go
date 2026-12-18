package handler

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"
)

var (
	manualWZYP  = regexp.MustCompile(`^https://wzyp\.cn/item/[a-zA-Z0-9]{1,32}$`)
	manual16688 = regexp.MustCompile(`^https://www\.16688\.(?:com\.cn|store)/goods/G[0-9]{1,24}$`)
	manualFee   = regexp.MustCompile(`^[0-9]{1,10}(\.[0-9]{1,6})?$`)
)

// A purchase describes a completed sale. Prices and listings may have changed
// since then, so recording it never depends on a network request.
func (h *WorkspaceHandler) preparePurchase(data map[string]any) (map[string]any, error) {
	var p struct {
		Shop        string     `json:"shop"`
		Source      string     `json:"source_id"`
		Title       string     `json:"title"`
		Product     string     `json:"product"`
		URL         string     `json:"url"`
		Currency    string     `json:"currency"`
		Unit        *int64     `json:"unit_price"`
		Quantity    int        `json:"quantity"`
		Amount      int64      `json:"amount"`
		Fee         string     `json:"payment_fee"`
		Trade       string     `json:"merchant_order"`
		Transaction string     `json:"transaction_no"`
		Method      string     `json:"method"`
		At          *time.Time `json:"at"`
		Operator    string     `json:"operator_name"`
		Payer       string     `json:"payer"`
		Project     string     `json:"project"`
		With        int64      `json:"with_order"`
		Members     int        `json:"expected_members"`
		Items       []string   `json:"items"`
	}
	raw, err := json.Marshal(data)
	if err != nil || json.Unmarshal(raw, &p) != nil {
		return nil, errors.New("请核对数量、实付总额和购买时间")
	}
	for _, v := range []*string{&p.Shop, &p.Source, &p.Title, &p.Trade, &p.Transaction, &p.Operator, &p.Project} {
		*v = strings.TrimSpace(*v)
		if len(*v) > 2048 || strings.IndexFunc(*v, unicode.IsControl) >= 0 {
			return nil, errors.New("请核对商家、商品和单号，交付内容请单独粘贴")
		}
	}
	if p.Shop == "" || (p.Product != "account" && p.Product != "phone" && p.Product != "fee") {
		return nil, errors.New("请填写商家名称并选择类别")
	}
	if p.Title == "" {
		p.Title = map[string]string{"phone": "接码权益", "account": "账号", "fee": "共用费用"}[p.Product]
	}
	platform := "manual"
	switch {
	case p.URL == "":
		p.Source = strings.ToLower(p.Shop)
	case manualWZYP.MatchString(p.URL):
		platform = "wzyp"
	case manual16688.MatchString(p.URL):
		platform = "16688"
	default:
		return nil, errors.New("请从商家卡片登记，或直接填写商家名称")
	}
	if p.Source == "" {
		return nil, errors.New("缺少商家标识")
	}
	if p.Currency == "" {
		p.Currency = "CNY"
	}
	if p.Method == "" {
		p.Method = "other"
	}
	if p.Operator == "" {
		p.Operator = "本人"
	}
	if p.Payer == "" {
		p.Payer = "personal"
	}
	if p.Amount <= 0 || p.Amount > 999999999999 || p.Unit != nil && (*p.Unit < 0 || *p.Unit > 999999999999) {
		return nil, errors.New("请填写实际支付的整单总额")
	}
	if p.At != nil && (p.At.IsZero() || p.At.After(time.Now().Add(time.Minute))) {
		return nil, errors.New("购买时间不能晚于当前时间")
	}
	if p.Quantity < 1 || p.Quantity > 10000 || len(p.Items) > 0 && p.Quantity != len(p.Items) || p.Product == "fee" && (p.Quantity != 1 || len(p.Items) > 0) {
		return nil, errors.New("请按每份一行填写，交付行数应与购买数量一致")
	}
	out := map[string]any{"shop": p.Shop, "source_id": p.Source, "product": p.Product, "title": p.Title, "url": p.URL,
		"platform": platform, "unit_price": p.Unit, "quantity": p.Quantity, "amount": p.Amount, "currency": p.Currency,
		"method": p.Method, "payer": p.Payer, "operator_name": p.Operator, "project": p.Project, "at": p.At,
		"merchant_order": p.Trade, "transaction_no": p.Transaction}
	if p.With > 0 {
		out["with_order"], out["expected_members"] = p.With, p.Members
	}
	if p.Fee != "" {
		if !manualFee.MatchString(p.Fee) {
			return nil, errors.New("请核对已含手续费，最多六位小数")
		}
		fee, _ := decimal.NewFromString(p.Fee)
		if fee.GreaterThan(decimal.New(p.Amount, -2)) {
			return nil, errors.New("手续费不能超过实付总额")
		}
		out["payment_fee"] = fee.String()
	}
	seen := make(map[[32]byte]int)
	sealed := make([]string, len(p.Items))
	fingerprints := make([]string, len(p.Items))
	for i, line := range p.Items {
		line = strings.TrimSpace(line)
		if line == "" || strings.ContainsAny(line, "\r\n\x00") {
			return nil, fmt.Errorf("请核对第 %d 份交付内容", i+1)
		}
		sum := sha256.Sum256([]byte(line))
		if prev := seen[sum]; prev > 0 {
			return nil, fmt.Errorf("第 %d 份与第 %d 份内容重复", i+1, prev)
		}
		seen[sum] = i + 1
		fingerprints[i] = hex.EncodeToString(sum[:])
		if h.cipher == nil {
			return nil, errors.New("本机加密不可用，未登记")
		}
		sealed[i], err = h.cipher.Encrypt(line)
		if err != nil || sealed[i] == "" {
			return nil, errors.New("交付内容加密失败，未登记")
		}
	}
	out["sealed"], out["fingerprints"] = sealed, fingerprints
	return out, nil
}

func (h *WorkspaceHandler) ReadDelivery(c *gin.Context) {
	middleware.SkipAudit(c)
	c.Header("Cache-Control", "no-store")
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	repo, ok := h.repo.(service.LiteDeliveryReader)
	if err != nil || id < 1 || !ok || h.cipher == nil || c.GetHeader("X-Lite-Console") != "1" {
		response.BadRequest(c, "请从库存查看交付内容")
		return
	}
	sealed, err := repo.DeliveryByUnit(c.Request.Context(), id)
	if err != nil {
		response.NotFound(c, "该份库存没有保存交付内容")
		return
	}
	value, err := h.cipher.Decrypt(sealed)
	if err != nil {
		response.InternalError(c, "无法解密交付内容，请核对本机密钥")
		return
	}
	response.Success(c, gin.H{"content": value})
}
