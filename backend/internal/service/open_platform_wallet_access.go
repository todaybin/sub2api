// 版权所有 (c) 2026 WorkMesh。保留所有权利。
package service

import (
	"context"
	"slices"
	"strings"
)

// Recheck the grant, identity and source session on every access and rotation.
const walletGrantSource = ` FROM open_platform_wallet_grants g
 JOIN open_platform_wallet_links l USING(app_id,merchant_id)
 JOIN ucenter_user_links u USING(global_uid)
 JOIN open_platform_merchants m ON m.id=g.merchant_id AND m.app_id=g.app_id
 JOIN open_platform_wallets w ON w.app_id=g.app_id AND w.merchant_id=g.merchant_id
 JOIN open_platform_applications a ON a.id=g.app_id
 JOIN users owner ON owner.id=a.owner_id
 WHERE g.revoked_at IS NULL AND g.expires_at>now() AND u.status='active'
 AND m.enabled AND m.account_type='external' AND a.mode='merchant' AND a.status='active'
 AND owner.status='active' AND owner.deleted_at IS NULL`

func (s *OpenPlatform) RotateWalletGrant(ctx context.Context, app int64, refresh string) (WalletAuthorization, error) {
	var out WalletAuthorization
	if !strings.HasPrefix(refresh, "owr_") || len(refresh) != 68 {
		return out, errOpenPlatformInvalid
	}
	var user, id int64
	var family string
	hash := openPlatformSecretHash(refresh)
	e := openPlatformOne(ctx, s.db, "SELECT g.id,u.user_id,g.session_family"+walletGrantSource+" AND g.app_id=$1 AND g.refresh_hash=$2", []any{app, hash}, &id, &user, &family)
	if e != nil || !s.ActiveUCSession(ctx, user, family) {
		return out, errOpenPlatformNotFound
	}
	var next, access string
	out.Access, access, e = walletSecret("owa_")
	if e != nil {
		return WalletAuthorization{}, e
	}
	out.Refresh, next, e = walletSecret("owr_")
	if e != nil {
		return WalletAuthorization{}, e
	}
	e = openPlatformOne(ctx, s.db, `UPDATE open_platform_wallet_grants SET access_hash=$3,refresh_hash=$4,access_until=least(expires_at,now()+interval '15 minutes')
 WHERE id=$1 AND refresh_hash=$2 AND revoked_at IS NULL AND expires_at>now() RETURNING expires_at,access_until`, []any{id, hash, access, next}, &out.Expires, &out.AccessUntil)
	if e != nil {
		return WalletAuthorization{}, e
	}
	return out, nil
}

func (s *OpenPlatform) WalletAccess(ctx context.Context, token, permission string) (int64, OpenPlatformBillingScope, error) {
	var scope OpenPlatformBillingScope
	var user int64
	var family string
	if !IsWalletAccess(token) {
		return 0, scope, errOpenPlatformInvalid
	}
	e := openPlatformOne(ctx, s.db, "SELECT g.id,g.app_id,w.id,m.external_user_id,u.user_id,g.session_family"+walletGrantSource+" AND g.access_hash=$1 AND g.access_until>now()", []any{openPlatformSecretHash(token)}, &scope.GrantID, &scope.AppID, &scope.WalletID, &scope.ExternalUserID, &user, &family)
	if e != nil || !s.ActiveUCSession(ctx, user, family) {
		return 0, scope, errOpenPlatformNotFound
	}
	app, e := s.Application(ctx, scope.AppID, 0)
	if e != nil || !slices.Contains(app.Permissions, permission) {
		return 0, scope, errOpenPlatformNotFound
	}
	scope.OwnerID = app.OwnerID
	if permission == "usage:read" {
		return 0, scope, nil
	}
	if app.Smart && app.InferenceKeyID != nil {
		scope.Smart = true
		return *app.InferenceKeyID, scope, nil
	}
	group, e := s.BoundInferenceGroup(ctx, app)
	if e != nil || group == nil || app.InferenceKeyID == nil {
		return 0, scope, ErrGroupNotAllowed
	}
	scope.AccountGroupID = group.ID
	return *app.InferenceKeyID, scope, nil
}

func (s *OpenPlatform) WalletAccessBalance(ctx context.Context, scope OpenPlatformBillingScope) (OpenPlatformWallet, error) {
	var w OpenPlatformWallet
	e := openPlatformOne(ctx, s.db, "SELECT id,balance::text,reserved::text,(balance-reserved)::text FROM open_platform_wallets WHERE app_id=$1 AND id=$2", []any{scope.AppID, scope.WalletID}, &w.ID, &w.Balance, &w.Reserved, &w.Available)
	return w, e
}
