package service

import (
	"context"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"log/slog"
	"net"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Only explicit diagnostic fields may reach this journal. Never pass a request,
// response, raw exception, profile, user-entered label or credential.
type LiteActivityInfo struct {
	ObservedAt    string   `json:"observed_at,omitempty"`
	Action        string   `json:"action,omitempty"`
	ParserVersion int      `json:"parser_version,omitempty"`
	Lines         int      `json:"lines,omitempty"`
	Recognized    []string `json:"recognized,omitempty"`

	FailureAt string   `json:"failure_at,omitempty"`
	ErrorType string   `json:"error_type,omitempty"`
	ErrorCode string   `json:"error_code,omitempty"`
	Origin    string   `json:"origin,omitempty"`
	Returned  []string `json:"returned,omitempty"`
	Missing   []string `json:"missing,omitempty"`
	BudgetMS  int64    `json:"budget_ms,omitempty"`
	ReceiptID int64    `json:"receipt_id,omitempty"`
	Expected  *int64   `json:"expected_delivered,omitempty"`
	Delivered *int64   `json:"delivered,omitempty"`

	Offset     int      `json:"offset,omitempty"`
	Method     string   `json:"method,omitempty"`
	Total      *int64   `json:"quoted_total,omitempty"`
	Fee        string   `json:"quoted_fee,omitempty"`
	DurationMS int64    `json:"duration_ms,omitempty"`
	Attempt    int      `json:"attempt,omitempty"`
	Status     int      `json:"http_status,omitempty"`
	Endpoint   string   `json:"endpoint,omitempty"`
	RetryMS    int64    `json:"retry_ms,omitempty"`
	Source     string   `json:"source,omitempty"`
	Item       string   `json:"item,omitempty"`
	Quantity   int64    `json:"quantity,omitempty"`
	Count      int      `json:"count,omitempty"`
	UnitID     int64    `json:"unit_id,omitempty"`
	CashID     int64    `json:"cash_id,omitempty"`
	HoldID     int64    `json:"hold_id,omitempty"`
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
type ClientActivityWriter interface {
	AddClientActivity(context.Context, string, LiteActivity) error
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
	case "record_purchase", "delete_purchase", "restore_purchase", "purge_purchase":
		return "purchase"
	case "deliver", "consume", "hold_phone", "release_phone", "spent_phone", "uncertain_phone", "review_phone", "bind", "rebind":
		return "inventory"
	case "reserve", "login", "login_material", "pause", "resume", "skip", "retry":
		return "authorization"
	case "correct":
		return "finance"
	}
	return ""
}

// Record the failure class, including wrapped transport errors. Keep variable
// provider payloads, session parameters and request URLs out of the journal.
var liteReasonCode = regexp.MustCompile(`^[A-Z][A-Z0-9_]{1,95}$`)

func (a *LiteActivity) Failure(err error, fallback string) {
	a.Outcome, a.Reason = "failed", fallback
	if err == nil {
		return
	}
	var app *infraerrors.ApplicationError
	if errors.As(err, &app) {
		a.Info.Status = int(app.Code)
		if liteReasonCode.MatchString(app.Reason) {
			a.Info.ErrorCode = app.Reason
		}
	}
	var dns *net.DNSError
	var cert x509.CertificateInvalidError
	var unknown x509.UnknownAuthorityError
	var host x509.HostnameError
	var network net.Error
	var op *net.OpError
	var deleted *OAuthDeletion
	switch {
	case errors.Is(err, context.Canceled):
		a.Reason = "interrupted"
	case errors.Is(err, context.DeadlineExceeded):
		a.Reason = "timeout"
	case errors.As(err, &dns):
		a.Reason = "dns"
	case errors.As(err, &unknown) || errors.As(err, &host) || errors.As(err, &cert):
		a.Reason = "tls"
	case errors.As(err, &network) && network.Timeout():
		a.Reason = "timeout"
	case errors.As(err, &op):
		a.Reason = "transport"
	case errors.Is(err, ErrLiteIdentity):
		a.Reason = "identity"
	case errors.As(err, &deleted):
		a.Reason = "account_deleted"
		if deleted.Reason == "account_deactivated" {
			a.Reason = deleted.Reason
		}
	case a.Info.Status == 401:
		a.Reason = "401"
	case a.Info.Status == 403:
		a.Reason = "forbidden"
	case a.Info.Status == 429:
		a.Reason = "throttled"
	case strings.Contains(a.Info.ErrorCode, "PROXY"):
		a.Reason = "proxy"
	case strings.HasSuffix(a.Info.ErrorCode, "_REQUEST_FAILED") || strings.HasSuffix(a.Info.ErrorCode, "_CLIENT_ERROR"):
		a.Reason = "network"
	case a.Info.Status >= 500:
		a.Reason = "upstream"
	}
	var types []string
	for i := 0; err != nil && i < 5; i++ {
		types = append(types, fmt.Sprintf("%T", err))
		err = errors.Unwrap(err)
	}
	a.Info.ErrorType = strings.Join(types, " → ")
}
