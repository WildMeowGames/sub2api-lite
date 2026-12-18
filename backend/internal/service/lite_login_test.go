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
	require.True(t, errors.Is(err, errLiteIdentity))
	for _, line := range []string{"demo@example.invalid", "demo@example.invalid--password--secret", "demo@example.invalid--------secret", "demo@example.invalid----password----secret----extra"} {
		_, err := ParseLiteLogin(line, "")
		require.EqualError(t, err, "login_credentials_missing")
	}
	_, err = ParseLiteLogin("demo@example.invalid----password----", "")
	require.NoError(t, err, "an account without TOTP can still finish a password-only login")
}
