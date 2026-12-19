package admin

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type liveSlots struct {
	service.ConcurrencyCache
	ids []int64
}

func (s *liveSlots) GetAccountConcurrencyBatch(_ context.Context, ids []int64) (map[int64]int, error) {
	s.ids = ids
	return map[int64]int{1: 2, 2: 0}, nil
}

func TestLiteLiveConcurrency(t *testing.T) {
	slots := &liveSlots{}
	h := &AccountHandler{concurrencyService: service.NewConcurrencyService(slots)}
	router := gin.New()
	router.POST("/", h.LiveConcurrency)
	post := func(body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest("POST", "/", strings.NewReader(body)))
		return rec
	}
	for _, ids := range []string{"", "0", "-2", "1,1", strings.Repeat("1,", 1000) + "2"} {
		require.Equal(t, 400, post(`{"account_ids":[`+ids+`]}`).Code)
	}
	require.Nil(t, slots.ids)
	rec := post(`{"account_ids":[1,2]}`)
	require.Equal(t, 200, rec.Code)
	require.Equal(t, []int64{1, 2}, slots.ids)
	require.Contains(t, rec.Body.String(), `"1":2`)
	require.Contains(t, rec.Body.String(), `"2":0`)
}
