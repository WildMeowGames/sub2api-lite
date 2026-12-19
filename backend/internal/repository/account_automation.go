package repository

import (
	"context"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

func (r *accountRepository) AutomationSettings(ctx context.Context) (s service.AccountAutomationSettings, err error) {
	db, err := r.audioDatabase()
	if err != nil {
		return s, err
	}
	err = db.QueryRowContext(ctx, `SELECT pause_on_degraded,auto_relogin_enabled FROM account_automation_config WHERE id=1`).
		Scan(&s.PauseOnDegraded, &s.AutoReloginEnabled)
	return
}

func (r *accountRepository) SetAutomationSettings(ctx context.Context, s service.AccountAutomationSettings) (service.AccountAutomationSettings, error) {
	db, err := r.audioDatabase()
	if err != nil {
		return s, err
	}
	err = db.QueryRowContext(ctx, `UPDATE account_automation_config SET pause_on_degraded=$1,auto_relogin_enabled=$2
 WHERE id=1 RETURNING pause_on_degraded,auto_relogin_enabled`, s.PauseOnDegraded, s.AutoReloginEnabled).
		Scan(&s.PauseOnDegraded, &s.AutoReloginEnabled)
	return s, err
}
