//go:build unit

package service

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

type longContextBillingRepoStub struct {
	accountRepoStub
	account          *Account
	accounts         []*Account
	createdAccount   *Account
	updateExtraCalls int
	bulkUpdateCalls  int
}

func (r *longContextBillingRepoStub) Create(_ context.Context, account *Account) error {
	account.ID = 1
	r.account = account
	r.createdAccount = account
	return nil
}

func (r *longContextBillingRepoStub) GetByID(_ context.Context, _ int64) (*Account, error) {
	return r.account, nil
}

func (r *longContextBillingRepoStub) GetByIDs(_ context.Context, _ []int64) ([]*Account, error) {
	if r.accounts != nil {
		return r.accounts, nil
	}
	if r.account == nil {
		return nil, nil
	}
	return []*Account{r.account}, nil
}

func (r *longContextBillingRepoStub) Update(_ context.Context, account *Account) error {
	r.account = account
	return nil
}

func (r *longContextBillingRepoStub) UpdateExtra(_ context.Context, _ int64, _ map[string]any) error {
	r.updateExtraCalls++
	return nil
}

func (r *longContextBillingRepoStub) BulkUpdate(_ context.Context, _ []int64, _ AccountBulkUpdate) (int64, error) {
	r.bulkUpdateCalls++
	return 1, nil
}

func TestLiteAccountPricing(t *testing.T) {
	for _, rate := range []float64{0, 1, 9} {
		account := &Account{Platform: PlatformOpenAI, Type: AccountTypeAPIKey, RateMultiplier: &rate, Extra: map[string]any{
			"upstream_billing_probe_enabled": true, "upstream_billing_probe": map[string]any{"status": "ok"}, "openai_long_context_billing_enabled": true,
			"training_allowed": true,
		}}
		require.Equal(t, 1.0, account.BillingRateMultiplier())
		require.False(t, *openAILongContextBillingGate(account))
		require.Equal(t, map[string]any{"training_allowed": true}, accountSettingsExtra(account.Extra))
	}
}
