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
