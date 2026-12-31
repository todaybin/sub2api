package service

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"regexp"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

var workMeshPersonalIdentity = regexp.MustCompile(`^workmesh:[a-zA-Z0-9._-]{1,64}:personal:[a-zA-Z0-9._-]{1,64}:user:[1-9][0-9]{0,18}$`)

type workMeshSmartRoutingRepository interface {
	BindWorkMeshSmartRouting(ctx context.Context, userID, keyID int64, appID, externalID, key string) error
	UsesWorkMeshSmartRouting(ctx context.Context, userID, keyID int64, appID string) (bool, error)
}

// BindWorkMeshSmartRouting 将已核验归属的默认智能 Key 绑定到签名集成。
func (s *APIKeyService) BindWorkMeshSmartRouting(ctx context.Context, userID, keyID int64, appID, externalID, fingerprint string) error {
	repo, ok := s.apiKeyRepo.(workMeshSmartRoutingRepository)
	if !ok {
		return infraerrors.ServiceUnavailable("KEY_ROUTING_UNAVAILABLE", "WorkMesh key routing repository unavailable")
	}
	expected, err := hex.DecodeString(fingerprint)
	if appID == "" || userID <= 0 || keyID <= 0 || !workMeshPersonalIdentity.MatchString(externalID) || err != nil || len(expected) != 8 {
		return infraerrors.BadRequest("INVALID_KEY_ROUTING_BINDING", "Invalid WorkMesh key routing binding")
	}
	key, ownerID, err := s.apiKeyRepo.GetKeyAndOwnerID(ctx, keyID)
	if err != nil {
		return err
	}
	digest := sha256.Sum256([]byte(key))
	if ownerID != userID || subtle.ConstantTimeCompare(digest[:8], expected) != 1 {
		return ErrAPIKeyNotFound
	}
	return repo.BindWorkMeshSmartRouting(ctx, userID, keyID, appID, externalID, key)
}

func (s *APIKeyService) usesWorkMeshSmartRouting(ctx context.Context, userID, keyID int64, appID string) (bool, error) {
	if repo, ok := s.apiKeyRepo.(workMeshSmartRoutingRepository); ok {
		return repo.UsesWorkMeshSmartRouting(ctx, userID, keyID, appID)
	}
	return false, nil
}

// WorkMeshSmartGroupsForKey 返回当前 Key 适用的有效专属分组和是否存在绑定。
func (s *APIKeyService) WorkMeshSmartGroupsForKey(ctx context.Context, key *APIKey) ([]Group, bool, error) {
	if key == nil || key.RoutingMode != "smart" || key.RoutingStrategy != "auto" {
		return nil, false, nil
	}
	bound, err := s.usesWorkMeshSmartRouting(ctx, key.UserID, key.ID, "")
	if err != nil || !bound {
		return nil, bound, err
	}
	groups, err := s.workMeshExclusiveGroups(ctx, key.UserID)
	return groups, true, err
}

func (s *APIKeyService) workMeshExclusiveGroups(ctx context.Context, userID int64) ([]Group, error) {
	repository, ok := s.groupRepo.(interface {
		ListActiveExclusive(context.Context) ([]Group, error)
	})
	if !ok || s.userSubRepo == nil {
		return nil, ErrSmartGroupUnavailable
	}
	groups, err := repository.ListActiveExclusive(ctx)
	if err != nil {
		return nil, fmt.Errorf("读取 WorkMesh 专属分组: %w", err)
	}
	subscriptions, err := s.userSubRepo.ListActiveByUserID(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("读取 WorkMesh 订阅分组: %w", err)
	}
	subscribed := make(map[int64]bool, len(subscriptions))
	for _, sub := range subscriptions {
		subscribed[sub.GroupID] = true
	}
	selected := make([]Group, 0, len(groups))
	for _, group := range groups {
		if group.IsExclusive && group.IsActive() && (!group.IsSubscriptionType() || group.AllowPointsBilling || subscribed[group.ID]) {
			selected = append(selected, group)
		}
	}
	return selected, nil
}

// PrepareApplicationGroups 对已鉴权的内部应用路由复用 WorkMesh 分组资格。
func (s *APIKeyService) PrepareApplicationGroups(ctx context.Context, key *APIKey, member bool) error {
	groups, err := s.workMeshExclusiveGroups(ctx, key.UserID)
	if err != nil {
		return err
	}
	key.SmartGroups = nil
	key.SmartGroupIDs = nil
	key.Group = nil
	key.GroupID = nil
	for i := range groups {
		g := &groups[i]
		if member && (!g.AllowPointsBilling || g.IsSubscriptionType()) {
			continue
		}
		key.SmartGroups = append(key.SmartGroups, g)
		key.SmartGroupIDs = append(key.SmartGroupIDs, g.ID)
	}
	return nil
}

// 应用密钥槽使用负编号，与普通 API Key 的正编号隔离。
func (s *APIKeyService) TrackApplicationSlot(ctx context.Context, id int64) func() {
	if id <= 0 || s == nil || s.concurrencyService == nil {
		return func() {}
	}
	return s.concurrencyService.trackSlot(ctx, -id)
}
func (s *APIKeyService) ApplicationConcurrency(ctx context.Context, keys []OpenPlatformKey) {
	if s == nil || s.concurrencyService == nil || len(keys) == 0 {
		return
	}
	cache, ok := s.concurrencyService.cache.(APIKeyConcurrencyCache)
	if !ok {
		return
	}
	ids := make([]int64, 0, len(keys))
	for _, k := range keys {
		ids = append(ids, -k.ID)
	}
	ctx, cancel := context.WithTimeout(ctx, apiKeyConcurrencyFetchTimeout)
	defer cancel()
	counts, err := cache.GetAPIKeyConcurrencyBatch(ctx, ids)
	if err != nil {
		return
	}
	for i := range keys {
		count := counts[-keys[i].ID]
		keys[i].CurrentConcurrency = &count
	}
}
