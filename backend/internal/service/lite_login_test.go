package service

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestLiteLoginMaterial(t *testing.T) {
	input, err := ParseLiteLogin(" Demo@example.invalid----sample-password----JBSWY3DPEHPK3PXP\r\n", "demo@example.invalid")
	require.NoError(t, err)
	require.Equal(t, "sample-password", input.Password)
	require.Equal(t, "JBSWY3DPEHPK3PXP", input.TOTP)
	_, err = ParseLiteLogin("demo@example.invalid----password----secret", "other@example.invalid")
	require.True(t, errors.Is(err, ErrLiteIdentity))
	for _, line := range []string{"demo@example.invalid", "demo@example.invalid--password--secret", "demo@example.invalid--------secret", "demo@example.invalid----password----secret----extra"} {
		_, err := ParseLiteLogin(line, "")
		require.EqualError(t, err, "login_credentials_missing")
	}
	_, err = ParseLiteLogin("demo@example.invalid----password----", "")
	require.NoError(t, err, "an account without TOTP can still finish a password-only login")
}

func TestLiteLoginRetries(t *testing.T) {
	for _, reason := range []string{"network", "dns", "timeout", "proxy_unreachable", "upstream", "login_runtime"} {
		for i, delay := range []int{30, 120, 600, 0} {
			require.Equal(t, delay, (LiteLogin{Retries: i}).RetryDelay(reason), reason)
		}
	}
	for _, reason := range []string{"account_deleted", "account_deactivated", "phone_verification_required", "email_verification_required", "security_check", "login_forbidden", "totp_rejected", "password_rejected", "identity", "changed"} {
		require.Zero(t, (LiteLogin{}).RetryDelay(reason), reason)
	}
}
