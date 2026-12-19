package service

import "github.com/Wei-Shaw/sub2api/internal/config"

// Shared by the untagged gateway tests and the unit billing suite.
func newTestBillingService() *BillingService {
	return NewBillingService(&config.Config{}, nil)
}
