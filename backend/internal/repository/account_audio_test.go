package repository

import (
	"context"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestLiteAudioPauseScheduling(t *testing.T) {
	for _, tc := range []struct {
		name, verdict, reason     string
		automatic, enabled, pause bool
	}{
		{"manual", service.AudioDegraded, "audio_unsupported", false, true, true},
		{"automatic", service.AudioDegraded, "audio_unsupported", true, true, true},
		{"manual_pause_disabled", service.AudioDegraded, "audio_unsupported", false, false, false},
		{"automatic_pause_disabled", service.AudioDegraded, "audio_unsupported", true, false, false},
		{"normal", service.AudioHealthy, "audio_accepted", false, true, false},
		{"timeout", service.AudioUnknown, "timeout", true, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db, mock, err := sqlmock.New()
			require.NoError(t, err)
			defer db.Close()
			repo := newAccountRepositoryWithSQL(nil, db, nil)
			account := &service.Account{ID: 7, Schedulable: true}
			result := service.AudioResult{CheckedAt: time.Now(), Verdict: tc.verdict, Reason: tc.reason, Automatic: tc.automatic}
			mock.ExpectBegin()
			var scan *service.AudioScan
			if tc.automatic {
				scan = &service.AudioScan{At: result.CheckedAt, Revision: 1}
				mock.ExpectQuery("SELECT revision FROM account_audio_config").WithArgs(scan.Revision, scan.At).
					WillReturnRows(sqlmock.NewRows([]string{"revision"}).AddRow(scan.Revision))
			}
			if tc.verdict == service.AudioDegraded {
				mock.ExpectQuery("SELECT pause_on_degraded FROM account_automation_config").
					WillReturnRows(sqlmock.NewRows([]string{"pause_on_degraded"}).AddRow(tc.enabled))
			}
			mock.ExpectExec("UPDATE accounts SET audio_check").
				WithArgs(account.ID, sqlmock.AnyArg(), tc.pause, "", tc.automatic, result.CheckedAt, sqlmock.AnyArg(), result.DurationMS).
				WillReturnResult(sqlmock.NewResult(0, 1))
			if tc.verdict != service.AudioUnknown {
				mock.ExpectExec("WITH target AS").WillReturnResult(sqlmock.NewResult(0, 0))
			}
			if tc.pause {
				mock.ExpectExec("INSERT INTO scheduler_outbox").WillReturnResult(sqlmock.NewResult(0, 1))
			}
			mock.ExpectCommit()
			saved, err := repo.SaveAudioResult(context.Background(), account, result, scan, "test-token")
			require.NoError(t, err)
			require.True(t, saved)
			require.NoError(t, mock.ExpectationsWereMet())
		})
	}
}
