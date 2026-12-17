package repository

import (
	"context"
	"errors"
	"testing"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"github.com/DATA-DOG/go-sqlmock"
	"github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
)

func TestEnsureSimpleModeStartupReusesWorkspace(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	client := ent.NewClient(ent.Driver(entsql.OpenDB(dialect.Postgres, db)))
	t.Cleanup(func() { _ = client.Close() })
	for _, table := range []string{"groups", "users", "groups", "api_keys", "settings"} {
		mock.ExpectQuery(`SELECT .*FROM "` + table + `"`).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(1))
	}
	require.NoError(t, ensureSimpleModeStartup(context.Background(), client, &config.Config{}))
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestEnsureSimpleModeStartupSeedingFailure(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	client := ent.NewClient(ent.Driver(entsql.OpenDB(dialect.Postgres, db)))
	t.Cleanup(func() { _ = client.Close() })
	seedErr := errors.New("group seeding failed")
	mock.ExpectQuery(`SELECT .*FROM "groups"`).WillReturnError(seedErr)
	cfg := &config.Config{RunMode: config.RunModeSimple, SimpleMode: config.SimpleModeConfig{AutoCreateDefaultGroups: true}}
	// No admin setup query is expected after a seeding failure.
	require.ErrorIs(t, ensureSimpleModeStartup(context.Background(), client, cfg), seedErr)
	require.NoError(t, mock.ExpectationsWereMet())
}
