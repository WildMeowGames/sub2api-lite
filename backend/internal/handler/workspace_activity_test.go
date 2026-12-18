package handler

import (
	"context"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"net/http"
	"net/http/httptest"
	"testing"
)

type liteAuthJournalStub struct {
	service.PersonalRepository
	events []service.LiteActivity
}

func (s *liteAuthJournalStub) AddActivity(_ context.Context, a service.LiteActivity) error {
	s.events = append(s.events, a)
	return nil
}
func TestLiteAuthorizationTrace(t *testing.T) {
	stub := &liteAuthJournalStub{}
	h := &WorkspaceHandler{repo: stub}
	r := gin.New()
	r.POST("/auth/:id", h.TrackAuthorization("apply_identity"), func(c *gin.Context) {
		c.MustGet("lite.authorization").(*service.LiteActivity).Failure(nil, "identity")
		c.String(http.StatusBadRequest, "secret error body")
	})
	for _, trace := range []string{uuid.NewString(), "private-access-token"} {
		stub.events = nil
		req := httptest.NewRequest("POST", "/auth/7", nil)
		req.Header.Set("X-Lite-Trace", trace)
		req.Header.Set("X-Lite-Job", "13")
		req.Header.Set("X-Lite-Account", "90")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		id := w.Header().Get("X-Lite-Trace")
		if uuid.Validate(id) != nil || uuid.Validate(trace) == nil && id != trace || len(stub.events) != 2 {
			t.Fatal(id, stub.events)
		}
		a, b := stub.events[0], stub.events[1]
		if a.Outcome != "started" || b.Outcome != "failed" || b.Reason != "identity" || a.Trace != b.Trace || b.Trace != id ||
			b.JobID != 13 || b.AccountID != 7 || b.Info.Status != 400 {
			t.Fatal(a, b)
		}
	}
}
