package repository

import (
	"context"
	"fmt"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/ent/apikey"
	"github.com/Wei-Shaw/sub2api/ent/group"
	"github.com/Wei-Shaw/sub2api/ent/user"
	"github.com/Wei-Shaw/sub2api/internal/service"
)

const simpleModeDefaultGroupDescription = service.PersonalGroupName

func ensureSimpleModeDefaultGroups(ctx context.Context, client *dbent.Client) error {
	if client == nil {
		return fmt.Errorf("nil ent client")
	}

	const platform = service.PlatformOpenAI
	const name = service.PersonalGroupName
	exists, err := client.Group.Query().
		Where(group.NameEQ(name), group.DeletedAtIsNil()).
		Exist(ctx)
	if err != nil {
		return fmt.Errorf("check group exists %s: %w", name, err)
	}
	if exists {
		return nil
	}

	_, err = client.Group.Create().
		SetName(name).
		SetDescription(simpleModeDefaultGroupDescription).
		SetPlatform(platform).
		SetStatus(service.StatusActive).
		SetSubscriptionType(service.SubscriptionTypeStandard).
		SetRateMultiplier(1.0).
		SetIsExclusive(false).
		SetAllowImageGeneration(service.DefaultAllowImageGenerationForPlatform(platform)).
		Save(ctx)
	if err != nil {
		if dbent.IsConstraintError(err) {
			// Concurrent server startups may race on creation; treat as success.
			return nil
		}
		return fmt.Errorf("create default group %s: %w", name, err)
	}
	return nil
}

// Only create a secret on first launch. An existing key keeps its ID and usage.
func ensurePersonalKey(ctx context.Context, client *dbent.Client, prefix string) error {
	ownerID, err := client.User.Query().Where(user.RoleEQ(service.RoleAdmin), user.DeletedAtIsNil()).OnlyID(ctx)
	if err != nil {
		return fmt.Errorf("load local owner: %w", err)
	}
	groupID, err := client.Group.Query().Where(group.NameEQ(service.PersonalGroupName), group.DeletedAtIsNil()).OnlyID(ctx)
	if err != nil {
		return err
	}
	exists, err := client.APIKey.Query().Where(apikey.UserIDEQ(ownerID), apikey.DeletedAtIsNil()).Exist(ctx)
	if err != nil || exists {
		return err
	}
	key, err := service.GeneratePersonalKey(prefix)
	if err != nil {
		return err
	}
	return client.APIKey.Create().SetUserID(ownerID).SetGroupID(groupID).
		SetName(service.PersonalGroupName).SetStatus(service.StatusActive).SetKey(key).
		OnConflict().DoNothing().Exec(ctx)
}
