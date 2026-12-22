// Copyright (c) 2026 WorkMesh. 保留所有权利。
package service

import (
	"context"
	"database/sql"
)

type OpenPlatformReferral struct {
	UserID   int64  `json:"user_id"`
	Username string `json:"username"`
}

func (s *OpenPlatform) EligibleMerchants(ctx context.Context, appID, after int64) ([]OpenPlatformReferral, error) {
	return openPlatformList(ctx, s.db, `SELECT u.id,u.username FROM users u
 JOIN user_affiliates f ON f.user_id=u.id JOIN open_platform_applications a ON a.owner_id=f.inviter_id
 WHERE a.id=$1 AND a.mode='merchant' AND a.status='active' AND u.id>$2
 AND u.status='active' AND u.deleted_at IS NULL
 AND NOT EXISTS (SELECT 1 FROM open_platform_merchants m WHERE m.app_id=a.id AND m.user_id=u.id)
 ORDER BY u.id LIMIT 100`, []any{appID, after}, func(rows *sql.Rows, r *OpenPlatformReferral) error { return rows.Scan(&r.UserID, &r.Username) })
}
