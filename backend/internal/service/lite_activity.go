package service

import (
	"context"
	"encoding/json"
	"log/slog"
	"time"

	"github.com/google/uuid"
)

// Only explicit diagnostic fields may reach this journal. Never pass a request,
// response, raw exception, profile, user-entered label or credential.
type LiteActivityInfo struct {
	Offset     int      `json:"offset,omitempty"`
	Method     string   `json:"method,omitempty"`
	Total      *int64   `json:"quoted_total,omitempty"`
	Fee        string   `json:"quoted_fee,omitempty"`
	DurationMS int64    `json:"duration_ms,omitempty"`
	Attempt    int      `json:"attempt,omitempty"`
	Status     int      `json:"http_status,omitempty"`
	RetryMS    int64    `json:"retry_ms,omitempty"`
	Source     string   `json:"source,omitempty"`
	Item       string   `json:"item,omitempty"`
	Quantity   int64    `json:"quantity,omitempty"`
	Count      int      `json:"count,omitempty"`
	UnitID     int64    `json:"unit_id,omitempty"`
	CashID     int64    `json:"cash_id,omitempty"`
	HoldID     int64    `json:"hold_id,omitempty"`
	ClaimID    int64    `json:"claim_id,omitempty"`
	Minimum    int      `json:"minimum,omitempty"`
	Maximum    *int     `json:"maximum,omitempty"`
	Price      *int64   `json:"unit_price,omitempty"`
	Methods    []string `json:"methods,omitempty"`
}
type LiteActivity struct {
	Trace, Scope, Step, Outcome, Reason string
	AccountID, OrderID, JobID           int64
	Info                                LiteActivityInfo
}
type LiteActivityFilter struct {
	Scope, Trace, Outcome               string
	AccountID, OrderID, JobID, BeforeID int64
	From, To, Before                    *time.Time
}
type LiteActivityReader interface {
	ListActivity(context.Context, LiteActivityFilter) (json.RawMessage, error)
}
type LiteActivityWriter interface {
	AddActivity(context.Context, LiteActivity) error
}

// Errors often arrive after the caller disconnects or the main transaction has
// rolled back. Write independently and retain an identifier in the process log
// if PostgreSQL itself is down.
func RecordLiteActivity(store any, a LiteActivity) {
	w, ok := store.(LiteActivityWriter)
	if !ok {
		return
	}
	if a.Trace == "" {
		a.Trace = uuid.NewString()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := w.AddActivity(ctx, a); err != nil {
		slog.Warn("Lite activity storage unavailable", "trace", a.Trace, "scope", a.Scope, "step", a.Step, "outcome", a.Outcome, "reason", a.Reason, "account_id", a.AccountID, "order_id", a.OrderID, "job_id", a.JobID)
	}
}

func LiteActionScope(op string) string {
	switch op {
	case "order", "receipt", "cancel":
		return "purchase"
	case "deliver", "replace", "consume", "hold_phone", "release_phone", "spent_phone", "uncertain_phone", "bind", "rebind":
		return "inventory"
	case "reserve", "pause", "resume", "skip", "retry":
		return "authorization"
	case "pay", "refund", "allocate", "correct", "voucher", "claim", "settle":
		return "finance"
	case "upstream_removed":
		return "account"
	}
	return ""
}
