// 版权所有 (c) 2026 WorkMesh。保留所有权利。
package service

import (
	"context"
	"regexp"
)

var portalPersonalPattern = regexp.MustCompile(`^workmesh:[A-Za-z0-9._-]{1,64}:personal:workmesh:user:[1-9][0-9]*$`)

func IsPortalPersonalAccount(external string) bool {
	return portalPersonalPattern.MatchString(external)
}

// CheckPortalOwner 只认可平台已开通的个人账号，远程编号和外部标识必须同时匹配。
func (s *OpenPlatform) CheckPortalOwner(ctx context.Context, owner int64, external string) error {
	if owner <= 0 || !IsPortalPersonalAccount(external) {
		return errOpenPlatformInvalid
	}
	var id int64
	return openPlatformOne(ctx, s.db, "SELECT id FROM users WHERE id=$1 AND external_id=$2 AND role='user' AND status='active' AND deleted_at IS NULL", []any{owner, external}, &id)
}
