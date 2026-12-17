package service

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestLiteAutoConcurrencyAccountSettings(t *testing.T) {
	for _, tt := range []struct {
		name             string
		extra            map[string]any
		saved, effective int
		invalid          bool
	}{
		{"legacy", nil, 10, 0, false},
		{"default", nil, 0, 0, false},
		{"auto", map[string]any{ConcurrencyModeKey: "auto"}, 7, 0, false},
		{"fixed", map[string]any{ConcurrencyModeKey: "fixed"}, 7, 7, false},
		{"invalid mode", map[string]any{ConcurrencyModeKey: "other"}, 1, 0, true},
		{"invalid fixed limit", map[string]any{ConcurrencyModeKey: "fixed"}, 0, 0, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			a, err := buildAccountForCreate(&CreateAccountInput{Platform: PlatformOpenAI, Type: AccountTypeOAuth, Concurrency: tt.saved}, tt.extra)
			if tt.invalid {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tt.effective, a.ConcurrencyLimit())
			require.Equal(t, tt.saved, a.Concurrency)
		})
	}
}
