package handler

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type clientObservation struct {
	Event    uuid.UUID `json:"event"`
	Trace    uuid.UUID `json:"trace"`
	At       time.Time `json:"at"`
	Order    int64     `json:"order"`
	Account  int64     `json:"account"`
	Job      int64     `json:"job"`
	Hold     int64     `json:"hold"`
	Action   string    `json:"action"`
	Reason   string    `json:"reason"`
	Lines    int       `json:"lines"`
	Fields   []string  `json:"fields"`
	Version  int       `json:"version"`
	Duration int64     `json:"duration_ms"`
}

func (o clientObservation) activity() (a service.LiteActivity, ok bool) {
	if o.Event == uuid.Nil || o.Trace == uuid.Nil || o.At.IsZero() || o.Order < 0 || o.Job < 0 || o.Hold < 0 || o.Account < 0 ||
		o.Duration < 0 || o.Duration > 86400000 {
		return a, false
	}
	a = service.LiteActivity{
		Trace: o.Trace.String(), Step: "browser_request", Scope: service.LiteActionScope(o.Action), Outcome: "attention",
		OrderID: o.Order, JobID: o.Job, AccountID: o.Account, Reason: o.Reason,
		Info: service.LiteActivityInfo{Source: "browser", Action: o.Action, ObservedAt: o.At.UTC().Format(time.RFC3339Nano),
			HoldID: o.Hold, DurationMS: o.Duration},
	}
	if o.Action == "receipt_parse" || o.Action == "bill_parse" {
		if o.Order < 1 || o.Version != 1 || o.Lines < 0 || o.Lines > 32001 || len(o.Fields) > 10 {
			return a, false
		}
		a.Scope, a.Step = "purchase", "receipt_parse"
		if o.Action == "bill_parse" {
			a.Scope, a.Step = "finance", "bill_parse"
		}
		a.Info.ParserVersion, a.Info.Lines = o.Version, o.Lines
		for _, key := range o.Fields {
			switch key {
			case "merchant_order", "transaction_no", "method", "quantity", "delivered", "payment_state", "page_amount", "amount", "payment_fee", "paid_at":
				a.Info.Recognized = append(a.Info.Recognized, key)
			default:
				return a, false
			}
		}
		switch o.Reason {
		case "parsed":
			a.Outcome = "ok"
		case "bill_unpaid", "bill_conflict", "bill_incomplete":
			if o.Action != "bill_parse" {
				return a, false
			}
			a.Outcome = "failed"
		case "ambiguous_receipt", "receipt_too_long", "receipt_no_reference", "receipt_delivery_overflow", "receipt_wrong_order", "receipt_wrong_transaction", "receipt_invalid":
			a.Outcome = "failed"
		default:
			return a, false
		}
		return a, true
	}
	switch o.Action {
	case "authorization_url", "exchange_identity", "apply_identity", "verify_renewal", "create_account":
		a.Scope = "authorization"
	}
	if a.Scope == "" {
		return a, false
	}
	switch o.Reason {
	case "browser_timeout", "browser_offline", "browser_network", "invalid_fields":
		return a, true
	}
	return a, false
}

// A client observation cannot claim that payment, receipt or authorization
// succeeded. The server records these outcomes in their own transactions.
func (h *WorkspaceHandler) ClientObservation(c *gin.Context) {
	middleware.SkipAudit(c)
	repo, ok := h.repo.(service.ClientActivityWriter)
	if !ok {
		response.InternalError(c, "操作日志不可用")
		return
	}
	var input clientObservation
	d := json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, 4096))
	d.DisallowUnknownFields()
	if d.Decode(&input) != nil || d.Decode(new(any)) != io.EOF {
		response.BadRequest(c, "诊断记录格式有误")
		return
	}
	event, ok := input.activity()
	if !ok {
		response.BadRequest(c, "诊断记录字段有误")
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(c.Request.Context()), 2*time.Second)
	defer cancel()
	if repo.AddClientActivity(ctx, input.Event.String(), event) != nil {
		response.InternalError(c, "诊断记录暂未保存")
		return
	}
	response.Success(c, true)
}
