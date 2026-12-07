//go:build unit

package service

import (
	"context"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
)

type workMeshRoutingKeyRepo struct {
	APIKeyRepository
	key      *APIKey
	bindings int
}

func (r *workMeshRoutingKeyRepo) UsesWorkMeshSmartRouting(_ context.Context, userID, keyID int64, appID string) (bool, error) {
	return userID == 9 && (keyID == 16 || keyID == 17 || keyID == 0 && appID == "studio"), nil
}

func (r *workMeshRoutingKeyRepo) GetKeyAndOwnerID(_ context.Context, keyID int64) (string, int64, error) {
	if keyID == 16 {
		return "fixture-key", 9, nil
	}
	return "", 0, ErrAPIKeyNotFound
}

func (r *workMeshRoutingKeyRepo) BindWorkMeshSmartRouting(_ context.Context, userID, keyID int64, appID, externalID, key string) error {
	r.bindings++
	return nil
}

func (r *workMeshRoutingKeyRepo) Create(_ context.Context, key *APIKey) error {
	key.ID = 17
	r.key = key
	return nil
}

type workMeshRoutingGroupRepo struct {
	GroupRepository
	groups []Group
}

func (r *workMeshRoutingGroupRepo) ListActiveExclusive(context.Context) ([]Group, error) {
	return r.groups, nil
}

func (r *workMeshRoutingGroupRepo) GetByIDLite(_ context.Context, id int64) (*Group, error) {
	for _, group := range r.groups {
		if group.ID == id {
			return &group, nil
		}
	}
	return nil, ErrGroupNotFound
}

func TestWorkMeshSmartRoutingFollowsExclusiveGroups(t *testing.T) {
	ctx := context.Background()
	user := &User{ID: 9, AllowedGroups: []int64{1}}
	groups := &workMeshRoutingGroupRepo{groups: []Group{
		{ID: 1, Status: StatusActive, IsExclusive: true},
		{ID: 2, Status: StatusActive, IsExclusive: true, SubscriptionType: SubscriptionTypeSubscription, AllowPointsBilling: true},
		{ID: 3, Status: StatusActive, IsExclusive: true, SubscriptionType: SubscriptionTypeSubscription},
		{ID: 4, Status: StatusActive},
		{ID: 5, Status: StatusDisabled, IsExclusive: true},
		{ID: 6, Status: StatusActive, IsExclusive: true, SubscriptionType: SubscriptionTypeSubscription},
	}}
	repo := &workMeshRoutingKeyRepo{}
	subs := &visibilitySubRepo{subscriptions: []UserSubscription{{UserID: 9, GroupID: 6,
		Status: SubscriptionStatusActive, ExpiresAt: time.Now().Add(time.Hour)}}}
	svc := &APIKeyService{apiKeyRepo: repo, groupRepo: groups, userRepo: &visibilityUserRepo{user: user}, userSubRepo: subs, cfg: &config.Config{}}
	old := APIKey{ID: 16, UserID: user.ID, User: user, RoutingMode: "smart", RoutingStrategy: "auto", SmartGroupIDs: []int64{1, 4}}
	require.NoError(t, svc.PrepareSmartAPIKey(ctx, &old))
	require.Equal(t, []int64{1, 2, 6}, old.SmartGroupIDs)
	require.Equal(t, []int64{1}, user.AllowedGroups)

	expiry := time.Now().Add(time.Hour)
	key, err := svc.Create(ctx, user.ID, CreateAPIKeyRequest{
		Name: "Studio", RoutingMode: "smart", RoutingStrategy: "auto", ManagedIntegrationAppID: "studio", ExactExpiresAt: &expiry,
	})
	require.NoError(t, err)
	require.Equal(t, "smart", repo.key.RoutingMode)
	require.Equal(t, "auto", repo.key.RoutingStrategy)
	require.Equal(t, []int64{1, 2, 6}, key.SmartGroupIDs)
	require.Equal(t, &expiry, key.ExpiresAt)

	groups.groups[0].Status = StatusDisabled
	groups.groups = append(groups.groups, Group{ID: 8, Status: StatusActive, IsExclusive: true})
	modelGroups, bound, err := svc.WorkMeshSmartGroupsForKey(ctx, key)
	require.NoError(t, err)
	require.True(t, bound)
	require.Len(t, modelGroups, 3)
	key.User = user
	require.NoError(t, svc.PrepareSmartAPIKey(ctx, key))
	require.Equal(t, []int64{2, 6, 8}, key.SmartGroupIDs)
	for i := range modelGroups {
		require.Equal(t, key.SmartGroupIDs[i], modelGroups[i].ID)
	}

	unmanaged := APIKey{ID: 99, UserID: user.ID, User: user, RoutingMode: "smart", RoutingStrategy: "auto", SmartGroupIDs: []int64{4}}
	require.NoError(t, svc.PrepareSmartAPIKey(ctx, &unmanaged))
	require.Len(t, unmanaged.SmartGroups, 1)
	require.EqualValues(t, 4, unmanaged.SmartGroups[0].ID)
}

func TestWorkMeshSmartRoutingChecksKeyOwnershipAndFingerprint(t *testing.T) {
	ctx := context.Background()
	repo := &workMeshRoutingKeyRepo{}
	svc := &APIKeyService{apiKeyRepo: repo}
	const external = "workmesh:fixture:personal:workmesh:user:9"
	const fingerprint = "66e7c82b49bb291d"
	require.ErrorIs(t, svc.BindWorkMeshSmartRouting(ctx, 8, 16, "studio", external, fingerprint), ErrAPIKeyNotFound)
	require.ErrorIs(t, svc.BindWorkMeshSmartRouting(ctx, 9, 16, "studio", external, "ffffffffffffffff"), ErrAPIKeyNotFound)
	require.Zero(t, repo.bindings)
	require.NoError(t, svc.BindWorkMeshSmartRouting(ctx, 9, 16, "studio", external, fingerprint))
	require.Equal(t, 1, repo.bindings)
}
