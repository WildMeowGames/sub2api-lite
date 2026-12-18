package handler

import (
	"context"
	"errors"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

type liteResultReader struct {
	service.PersonalRepository
	request string
}

func (r liteResultReader) LookupLiteWrite(_ context.Context, id, action string, job int64) (service.LiteWriteResult, error) {
	if action == "correct" {
		return service.LiteWriteResult{}, errors.New("read error")
	}
	if id == r.request && action == "record_purchase" {
		return service.LiteWriteResult{Committed: true, OrderID: 18, ID: 18}, nil
	}
	return service.LiteWriteResult{}, nil
}
func TestLiteBookResult(t *testing.T) {
	r := gin.New()
	id := uuid.NewString()
	h := WorkspaceHandler{repo: liteResultReader{request: id}}
	r.GET("/results/:request", h.BookResult)
	for _, tc := range []struct {
		query string
		code  int
		want  string
	}{
		{id + "?action=record_purchase", 200, `"committed":true`},
		{id + "?action=delete_purchase", 200, `"committed":false`},
		{id + "?action=restore_purchase", 200, `"committed":false`},
		{id + "?action=purge_purchase", 200, `"committed":false`},
		{id + "?action=deliver", 200, `"committed":false`},
		{uuid.NewString() + "?action=record_purchase", 200, `"committed":false`},
		{id + "?action=create_account", 400, "请核对"},
		{id + "?action=create_account&job=8", 200, `"committed":false`},
		{id + "?action=correct", 500, "暂时无法"},
		{id + "?action=refund", 400, "请核对"},
		{id + "?action=voucher", 400, "请核对"},
		{id + "?action=claim", 400, "请核对"},
		{id + "?action=settle", 400, "请核对"},
		{id + "?action=review_delivery", 400, "请核对"},
		{"invalid?action=record_purchase", 400, "请核对"},
		{id + "?action=unknown", 400, "请核对"},
	} {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest("GET", "/results/"+tc.query, nil))
		require.Equal(t, tc.code, w.Code)
		require.Contains(t, w.Body.String(), tc.want)
		require.Equal(t, "no-store", w.Header().Get("Cache-Control"))
	}
}
