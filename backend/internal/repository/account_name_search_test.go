package repository

import (
	"github.com/stretchr/testify/require"
	"strings"
	"testing"
)

func TestMatchesAccountName(t *testing.T) {
	for _, query := range []string{"传统", "chuantong", "ct", "ct alice", "alice@exa", "ctai"} {
		require.True(t, matchesAccountName(strings.Fields(query), "传统AI", "Alice@Example.test"), query)
	}
	require.False(t, matchesAccountName([]string{"unrelated"}, "传统AI", "Alice@Example.test"))
}
