//go:build unit

package service

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
)

type settingPublicRepoStub struct {
	values map[string]string
	err    error
}

func (s *settingPublicRepoStub) Get(ctx context.Context, key string) (*Setting, error) {
	panic("unexpected Get call")
}

func (s *settingPublicRepoStub) GetValue(ctx context.Context, key string) (string, error) {
	panic("unexpected GetValue call")
}

func (s *settingPublicRepoStub) Set(ctx context.Context, key, value string) error {
	panic("unexpected Set call")
}

func (s *settingPublicRepoStub) GetMultiple(ctx context.Context, keys []string) (map[string]string, error) {
	if s.err != nil {
		return nil, s.err
	}
	out := make(map[string]string, len(keys))
	for _, key := range keys {
		if value, ok := s.values[key]; ok {
			out[key] = value
		}
	}
	return out, nil
}

func (s *settingPublicRepoStub) SetMultiple(ctx context.Context, settings map[string]string) error {
	panic("unexpected SetMultiple call")
}

func (s *settingPublicRepoStub) GetAll(ctx context.Context) (map[string]string, error) {
	panic("unexpected GetAll call")
}

func (s *settingPublicRepoStub) Delete(ctx context.Context, key string) error {
	panic("unexpected Delete call")
}

func TestSettingService_GetPublicSettings_ExposesTablePreferences(t *testing.T) {
	repo := &settingPublicRepoStub{
		values: map[string]string{
			SettingKeyTableDefaultPageSize: "50",
			SettingKeyTablePageSizeOptions: "[20,50,100]",
		},
	}
	svc := NewSettingService(repo, &config.Config{})

	settings, err := svc.GetPublicSettings(context.Background())
	require.NoError(t, err)
	require.Equal(t, 50, settings.TableDefaultPageSize)
	require.Equal(t, []int{20, 50, 100}, settings.TablePageSizeOptions)
}

func TestSettingService_GetPublicSettings_ExposesAllowUserViewErrorRequests(t *testing.T) {
	repo := &settingPublicRepoStub{
		values: map[string]string{
			SettingKeyAllowUserViewErrorRequests: "true",
		},
	}
	svc := NewSettingService(repo, &config.Config{})

	settings, err := svc.GetPublicSettings(context.Background())
	require.NoError(t, err)
	require.True(t, settings.AllowUserViewErrorRequests)
}

func TestLocalWorkspaceIgnoresLegacyWebsiteSettings(t *testing.T) {
	repo := &settingPublicRepoStub{values: map[string]string{
		SettingKeyRegistrationEnabled: "true", SettingKeySubscriptionEnabled: "true",
		"payment_enabled": "true", SettingKeyAffiliateEnabled: "true",
		SettingKeyTotpEnabled: "true", SettingKeyPasswordResetEnabled: "true",
		SettingKeyCompactHomeEnabled: "true", SettingKeyInvitationCodeEnabled: "true",
		SettingKeySiteName: "old portal", SettingKeyHomeContent: "old homepage",
	}}
	svc := NewSettingService(repo, &config.Config{})
	public, err := svc.GetPublicSettings(context.Background())
	require.NoError(t, err)
	require.Equal(t, "Sub2API Lite", public.SiteName)
	injected, err := svc.GetPublicSettingsForInjection(context.Background())
	require.NoError(t, err)
	data, err := json.Marshal(injected)
	require.NoError(t, err)
	require.NotContains(t, string(data), "old homepage")
	require.Contains(t, string(data), "Sub2API Lite")
	for _, key := range []string{"registration_enabled", "payment_enabled", "channel_monitor", "available_channels", "subscription_enabled", "affiliate_enabled", "password_reset_enabled"} {
		require.NotContains(t, string(data), key)
	}
}
