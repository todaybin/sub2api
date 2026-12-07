package repository

import (
	"context"
	"fmt"
	"time"

	entsql "entgo.io/ent/dialect/sql"
	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/ent/apikey"
	"github.com/Wei-Shaw/sub2api/internal/service"
)

func managedAPIKeyOrigin(appID string) func(*entsql.Selector) {
	return func(s *entsql.Selector) {
		s.Where(entsql.EQ(s.C("managed_integration_app_id"), appID))
	}
}

func (r *apiKeyRepository) FindManagedAPIKey(ctx context.Context, userID, keyID int64, appID string) (*service.APIKey, error) {
	row, err := r.activeQuery().Where(apikey.UserIDEQ(userID), apikey.IDEQ(keyID), managedAPIKeyOrigin(appID)).Only(ctx)
	if dbent.IsNotFound(err) {
		return nil, service.ErrAPIKeyNotFound
	}
	if err != nil {
		return nil, err
	}
	return apiKeyEntityToService(row), nil
}

func (r *apiKeyRepository) DeleteManagedAPIKey(ctx context.Context, key *service.APIKey, appID string) error {
	tombstone := fmt.Sprintf("__deleted__%d__%d", key.ID, time.Now().UnixNano())
	result, err := r.sql.ExecContext(ctx, `
		UPDATE api_keys SET key = $1, deleted_at = NOW(), updated_at = NOW()
		WHERE user_id = $2 AND id = $3 AND managed_integration_app_id = $4
		AND name = $5 AND expires_at IS NOT DISTINCT FROM $6 AND deleted_at IS NULL`,
		tombstone, key.UserID, key.ID, appID, key.Name, key.ExpiresAt)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err == nil && count == 0 {
		return service.ErrManagedAPIKeyConflict
	}
	return err
}
