//go:build unit

package repository

import (
	"context"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/require"
)

func TestUsageTrendByModel(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close()
	repo := &usageLogRepository{sql: db}
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	end := start.Add(24 * time.Hour)
	rows := sqlmock.NewRows([]string{"date", "requests", "input", "output", "creation", "read", "total", "cost", "actual", "trend_model", "account_cost"}).
		AddRow("2026-01-01 08:00", 1, 10, 2, 0, 3, 15, 0.12, 0.1, "model-a", 0.05).
		AddRow("2026-01-01 08:00", 3, 20, 8, 2, 0, 30, 0.24, 0.2, "model-b", 0.1)
	mock.ExpectQuery(`TO_CHAR\(created_at AT TIME ZONE \$3, 'YYYY-MM-DD HH24:00'\).*COALESCE\(NULLIF\(TRIM\(requested_model\).*AS trend_model.*FROM usage_logs.*account_id = \$4 GROUP BY date, trend_model ORDER BY date, trend_model`).
		WithArgs(start, end, "UTC", int64(7)).WillReturnRows(rows)
	points, err := repo.GetUsageTrendWithUsageFilters(context.Background(), start, end, "hour", UsageLogFilters{
		TrendByModel: true, AccountID: 7,
	})
	require.NoError(t, err)
	require.Len(t, points, 2)
	require.Equal(t, points[0].Date, points[1].Date)
	require.Equal(t, "model-a", points[0].Model)
	require.Equal(t, "model-b", points[1].Model)
	require.Equal(t, int64(45), points[0].TotalTokens+points[1].TotalTokens)
	require.Equal(t, 0.05, points[0].AccountCost)
	require.NoError(t, mock.ExpectationsWereMet())
}
