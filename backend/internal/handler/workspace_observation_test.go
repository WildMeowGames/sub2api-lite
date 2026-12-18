package handler

import (
	"github.com/google/uuid"
	"testing"
	"time"
)

func TestLiteClientObservation(t *testing.T) {
	o := clientObservation{Event: uuid.New(), Trace: uuid.New(), Order: 1, At: time.Now(), Action: "receipt_parse", Version: 1,
		Reason: "ambiguous_receipt", Fields: []string{"merchant_order", "delivered"}}
	a, ok := o.activity()
	if !ok || a.Step != "receipt_parse" || a.Scope != "purchase" || a.Outcome != "failed" || a.Info.Source != "browser" {
		t.Fatal(a)
	}
	o.Fields = append(o.Fields, "private data")
	if _, ok := o.activity(); ok {
		t.Fatal("arbitrary receipt data")
	}
	o.Action, o.Reason = "pay", "payment_posted"
	if _, ok := o.activity(); ok {
		t.Fatal("browser claimed a payment")
	}
	o.Action, o.Reason = "exchange_identity", "browser_timeout"
	a, ok = o.activity()
	if !ok || a.Scope != "authorization" || len(a.Info.Recognized) != 0 || a.Outcome != "attention" {
		t.Fatal(a)
	}
	o.Action, o.Reason = "unexpected", "browser_network"
	if _, ok := o.activity(); ok {
		t.Fatal("arbitrary action")
	}
}

func TestLiteBillObservationIsDiagnosticOnly(t *testing.T) {
	o := clientObservation{Event: uuid.New(), Trace: uuid.New(), Order: 3, At: time.Now(), Action: "bill_parse",
		Version: 1, Reason: "bill_conflict", Fields: []string{"amount", "transaction_no"}}
	a, ok := o.activity()
	if !ok || a.Step != "bill_parse" || a.Scope != "finance" || a.Outcome != "failed" {
		t.Fatal(a)
	}
	o.Reason = "payment_posted"
	if _, ok = o.activity(); ok {
		t.Fatal("browser cannot confirm funds")
	}
	o.Reason, o.Fields = "parsed", []string{"private detail"}
	if _, ok = o.activity(); ok {
		t.Fatal("raw statement in diagnostics")
	}
}
