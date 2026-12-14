package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

// ErrManagedAPIKeyConflict 表示密钥在上次读取后已变化。
var ErrManagedAPIKeyConflict = infraerrors.Conflict("API_KEY_VERSION_CONFLICT", "api key changed")

type managedAPIKeyRepository interface {
	FindManagedAPIKey(context.Context, int64, int64, string) (*APIKey, error)
	DeleteManagedAPIKey(context.Context, *APIKey, string) error
}

// ManagedKeyVersion 只跟踪用户可编辑的字段，密钥的使用记录不引发保存冲突。
func ManagedKeyVersion(key *APIKey) string {
	expiry := ""
	if key.ExpiresAt != nil {
		expiry = key.ExpiresAt.UTC().Truncate(time.Microsecond).Format(time.RFC3339Nano)
	}
	digest := sha256.Sum256([]byte(expiry + "\x00" + key.Name))
	return hex.EncodeToString(digest[:])
}

// FindManagedAPIKey 校验密钥属于当前用户和当前集成。
func (s *APIKeyService) FindManagedAPIKey(ctx context.Context, userID, keyID int64, appID string) (*APIKey, error) {
	repo, ok := s.apiKeyRepo.(managedAPIKeyRepository)
	if !ok || appID == "" {
		return nil, ErrAPIKeyNotFound
	}
	return repo.FindManagedAPIKey(ctx, userID, keyID, appID)
}

// DeleteManagedAPIKey 按版本撤销密钥并立即刷新鉴权缓存。
func (s *APIKeyService) DeleteManagedAPIKey(ctx context.Context, userID, keyID int64, appID string, version string) error {
	key, err := s.FindManagedAPIKey(ctx, userID, keyID, appID)
	if err != nil {
		return err
	}
	if ManagedKeyVersion(key) != version {
		return ErrManagedAPIKeyConflict
	}
	repo, ok := s.apiKeyRepo.(managedAPIKeyRepository)
	if !ok {
		return ErrAPIKeyNotFound
	}
	if err := repo.DeleteManagedAPIKey(ctx, key, appID); err != nil {
		return err
	}
	s.InvalidateAuthCacheByKey(ctx, key.Key)
	s.lastUsedTouchL1.Delete(keyID)
	return nil
}
