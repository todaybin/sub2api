package repository

import (
	"context"
	"fmt"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

func (r *apiKeyRepository) BindWorkMeshSmartRouting(ctx context.Context, userID, keyID int64, appID, externalID, key string) error {
	result, err := r.sql.ExecContext(ctx, `
		INSERT INTO workmesh_smart_routing_bindings (user_id, default_key_id, integration_app_id)
		SELECT u.id, k.id, $3
		FROM users u JOIN api_keys k ON k.user_id = u.id
		WHERE u.id = $1 AND k.id = $2 AND u.external_id = $4 AND k.key = $5
			AND u.deleted_at IS NULL AND k.deleted_at IS NULL AND u.status = 'active'
			AND k.status = 'active' AND (k.expires_at IS NULL OR k.expires_at > NOW())
			AND k.routing_mode = 'smart' AND k.routing_strategy = 'auto' AND k.group_id IS NULL
			AND k.managed_integration_app_id IS NULL
		ON CONFLICT (user_id, integration_app_id) DO NOTHING`,
		userID, keyID, appID, externalID, key)
	if err != nil {
		return fmt.Errorf("登记 WorkMesh 智能路由绑定: %w", err)
	}
	count, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("确认 WorkMesh 智能路由绑定: %w", err)
	}
	if count == 1 {
		return nil
	}
	var existing bool
	err = scanSingleRow(ctx, r.sql, `
		SELECT EXISTS (
			SELECT 1 FROM workmesh_smart_routing_bindings b
			JOIN users u ON u.id = b.user_id
			JOIN api_keys k ON k.id = b.default_key_id AND k.user_id = b.user_id
			WHERE b.user_id = $1 AND b.default_key_id = $2 AND b.integration_app_id = $3
				AND u.external_id = $4 AND k.key = $5
				AND u.deleted_at IS NULL AND k.deleted_at IS NULL AND u.status = 'active'
				AND k.status = 'active' AND (k.expires_at IS NULL OR k.expires_at > NOW())
				AND k.routing_mode = 'smart' AND k.routing_strategy = 'auto' AND k.group_id IS NULL
				AND k.managed_integration_app_id IS NULL
		)`, []any{userID, keyID, appID, externalID, key}, &existing)
	if err != nil {
		return fmt.Errorf("核对 WorkMesh 智能路由绑定: %w", err)
	}
	if !existing {
		return service.ErrAPIKeyNotFound
	}
	return nil
}

func (r *apiKeyRepository) UsesWorkMeshSmartRouting(ctx context.Context, userID, keyID int64, appID string) (bool, error) {
	var found bool
	err := scanSingleRow(ctx, r.sql, `
		SELECT EXISTS (
			SELECT 1 FROM workmesh_smart_routing_bindings b
			WHERE b.user_id = $1 AND (
				($2 = 0 AND b.integration_app_id = $3)
				OR b.default_key_id = $2
				OR EXISTS (
					SELECT 1 FROM api_keys k WHERE k.id = $2 AND k.user_id = b.user_id
						AND k.managed_integration_app_id = b.integration_app_id AND k.deleted_at IS NULL
				)
			)
		)`, []any{userID, keyID, appID}, &found)
	if err != nil {
		return false, fmt.Errorf("读取 WorkMesh 智能路由绑定: %w", err)
	}
	return found, nil
}
