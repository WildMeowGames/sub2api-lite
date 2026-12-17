//go:build integration

package repository

import (
	"context"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/ent/group"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestEnsureSimpleModeDefaultGroups_CreatesMissingDefaults(t *testing.T) {
	ctx := context.Background()
	tx := testEntTx(t)
	client := tx.Client()

	seedCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	require.NoError(t, ensureSimpleModeDefaultGroups(seedCtx, client))

	require.NoError(t, ensureSimpleModeDefaultGroups(seedCtx, client))
	defaultGroup, err := client.Group.Query().
		Where(group.NameEQ(service.PersonalGroupName), group.DeletedAtIsNil()).
		Only(ctx)
	require.NoError(t, err)
	require.Equal(t, service.PlatformOpenAI, defaultGroup.Platform)

	otherDefaults, err := client.Group.Query().
		Where(group.PlatformNEQ(service.PlatformOpenAI), group.DescriptionEQ(simpleModeDefaultGroupDescription), group.DeletedAtIsNil()).
		Count(ctx)
	require.NoError(t, err)
	require.Zero(t, otherDefaults)
}
