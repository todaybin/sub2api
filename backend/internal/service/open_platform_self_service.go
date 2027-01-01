// 版权所有 (c) 2026 WorkMesh。保留所有权利。
package service

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/payment"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"os"
	"slices"
	"strings"
	"unicode/utf8"
)

var applicationScopes = []string{"app:read", "inference", "recharge", "merchants:manage", "points:transfer", "usage:read", "webhook:manage"}

// ApplicationPermissions 复用密钥的权限标识，空列表表示暂停全部业务。
type ApplicationPermissions []string

func (p *ApplicationPermissions) Scan(value any) error {
	var raw string
	switch v := value.(type) {
	case string:
		raw = v
	case []byte:
		raw = string(v)
	default:
		return errOpenPlatformInvalid
	}
	*p = ApplicationPermissions{}
	if raw != "" {
		*p = strings.Split(raw, ",")
	}
	return nil
}
func validPermissions(in []string) bool {
	for i, p := range in {
		if !slices.Contains(applicationScopes, p) || slices.Contains(in[:i], p) {
			return false
		}
	}
	return true
}
func applicationCipherKey() ([]byte, error) {
	key, err := hex.DecodeString(os.Getenv("SUB2API_APPLICATION_KEY_ENCRYPTION_KEY"))
	if err != nil || len(key) != 32 {
		return nil, infraerrors.ServiceUnavailable("APPLICATION_ENCRYPTION_UNAVAILABLE", "应用密钥加密配置不可用")
	}
	return key, nil
}
func issueApplicationKey(ctx context.Context, db openPlatformSQL, id int64, name string, scopes []string) (OpenPlatformKey, error) {
	var k OpenPlatformKey
	name = strings.TrimSpace(name)
	if scopes == nil {
		scopes = applicationScopes
	}
	if name == "" || utf8.RuneCountInString(name) > 100 || len(scopes) == 0 || !validPermissions(scopes) {
		return k, errOpenPlatformInvalid
	}
	kek, err := applicationCipherKey()
	if err != nil {
		return k, err
	}
	secret, digest, err := newOpenPlatformSecret()
	if err != nil {
		return k, err
	}
	ciphertext, err := payment.Encrypt(secret, kek)
	if err != nil {
		return k, err
	}
	k.Name, k.Scopes, k.MaskedKey = name, scopes, secret[:8]+"…"+secret[len(secret)-4:]
	err = openPlatformOne(ctx, db, `INSERT INTO open_platform_keys(app_id,name,key_hash,scopes,masked_key,secret_ciphertext,encryption_version)
 SELECT id,$2,$3,$4,$5,$6,1 FROM open_platform_applications WHERE id=$1 AND status='active' RETURNING id,created_at`, []any{id, name, digest, strings.Join(scopes, ","), k.MaskedKey, ciphertext}, &k.ID, &k.CreatedAt)
	if err == nil {
		k.Secret = secret
		k.CanReveal = true
	}
	return k, err
}

// RevealApplicationKey 仅向本人提供未吊销的普通应用密钥。
func (s *OpenPlatform) RevealApplicationKey(ctx context.Context, owner, app, key int64) (string, error) {
	var cipher, digest string
	err := openPlatformOne(ctx, s.db, `SELECT k.secret_ciphertext,k.key_hash FROM open_platform_keys k JOIN open_platform_applications a ON a.id=k.app_id JOIN users u ON u.id=a.owner_id
 WHERE a.owner_id=$1 AND a.id=$2 AND k.id=$3 AND a.status='active' AND k.revoked_at IS NULL AND k.merchant_id IS NULL AND k.encryption_version=1 AND u.status='active' AND u.deleted_at IS NULL`, []any{owner, app, key}, &cipher, &digest)
	if err != nil {
		return "", err
	}
	kek, err := applicationCipherKey()
	if err != nil {
		return "", err
	}
	secret, err := payment.Decrypt(cipher, kek)
	if err != nil || openPlatformSecretHash(secret) != digest {
		return "", fmt.Errorf("应用密钥解密失败")
	}
	return secret, nil
}
func (s *OpenPlatform) createActive(ctx context.Context, in OpenPlatformApplicationInput) (OpenPlatformApplication, error) {
	var a OpenPlatformApplication
	if in.Permissions == nil {
		in.Permissions = applicationScopes
	}
	if !validPermissions(in.Permissions) || len(in.CreationID) > 128 {
		return a, errOpenPlatformInvalid
	}
	// 省略旧模式时启用智能路由，并保留会员钱包能力。
	smart := in.Mode == ""
	raw, _ := json.Marshal(in)
	if smart {
		in.Mode = "merchant"
	}
	hash := openPlatformSecretHash(string(raw))
	err := s.transact(ctx, func(db *dbent.Client) error {
		e := openPlatformOne(ctx, db, `INSERT INTO open_platform_applications(owner_id,name,purpose,mode,status,permissions,source_client,creation_id,creation_hash,smart_routing)
 SELECT id,$2,$3,$4,'active',$5,$6,NULLIF($7,''),$8,$9 FROM users WHERE id=$1 AND deleted_at IS NULL AND status='active'
 ON CONFLICT(owner_id,source_client,creation_id) DO NOTHING RETURNING id`, []any{in.OwnerID, in.Name, in.Purpose, in.Mode, strings.Join(in.Permissions, ","), in.SourceClient, in.CreationID, hash, smart}, &a.ID)
		if e == errOpenPlatformNotFound && in.CreationID != "" {
			var stored string
			if e = openPlatformOne(ctx, db, "SELECT id,creation_hash FROM open_platform_applications WHERE owner_id=$1 AND source_client=$2 AND creation_id=$3", []any{in.OwnerID, in.SourceClient, in.CreationID}, &a.ID, &stored); e != nil {
				return e
			}
			if stored != hash {
				return errOpenPlatformConflict
			}
			return nil
		}
		if e != nil {
			return e
		}
		return initializeApplication(ctx, db, a.ID)
	})
	if err != nil {
		return OpenPlatformApplication{}, err
	}
	return s.Application(ctx, a.ID, in.OwnerID)
}
func initializeApplication(ctx context.Context, db *dbent.Client, id int64) error {
	if _, err := db.ExecContext(ctx, "INSERT INTO open_platform_wallets(app_id) SELECT id FROM open_platform_applications WHERE id=$1 AND NOT smart_routing ON CONFLICT DO NOTHING", id); err != nil {
		return err
	}
	if _, err := issueApplicationKey(ctx, db, id, "默认密钥", nil); err != nil {
		return err
	}
	var smart bool
	var owner int64
	if err := openPlatformOne(ctx, db, "SELECT smart_routing,owner_id FROM open_platform_applications WHERE id=$1", []any{id}, &smart, &owner); err != nil {
		return err
	}
	if smart {
		return initializeSmartRoute(ctx, db, id, owner)
	}
	groups, err := NewOpenPlatform(db).InferenceGroups(ctx, id)
	if err != nil {
		return err
	}
	if len(groups) == 1 {
		return bindInferenceGroup(ctx, db, id, groups[0].ID)
	}
	return nil
}

// ActivateApplication 仅允许本人一次性开通历史待审申请。
func (s *OpenPlatform) ActivateApplication(ctx context.Context, owner, id int64) error {
	return s.transact(ctx, func(db *dbent.Client) error {
		var status string
		if err := openPlatformOne(ctx, db, "SELECT status FROM open_platform_applications WHERE id=$1 AND owner_id=$2 FOR UPDATE", []any{id, owner}, &status); err != nil {
			return err
		}
		if status == "active" {
			return nil
		}
		if status != "pending" {
			return errOpenPlatformConflict
		}
		if _, err := db.ExecContext(ctx, "UPDATE open_platform_applications SET status='active',version=version+1 WHERE id=$1", id); err != nil {
			return err
		}
		return initializeApplication(ctx, db, id)
	})
}

// ApplicationEdit 不接受钱包、计费模式、归属或分组变更。
type ApplicationEdit struct {
	Name        *string  `json:"name"`
	Permissions []string `json:"permissions"`
	Version     int64    `json:"version"`
}

func (s *OpenPlatform) EditApplication(ctx context.Context, owner, id int64, in ApplicationEdit) (OpenPlatformApplication, error) {
	a, err := s.Application(ctx, id, owner)
	if err != nil {
		return a, err
	}
	if owner <= 0 || in.Version < 1 || (in.Name == nil && in.Permissions == nil) || !validPermissions(in.Permissions) {
		return a, errOpenPlatformInvalid
	}
	if in.Name != nil {
		a.Name = strings.TrimSpace(*in.Name)
	}
	if a.Name == "" || utf8.RuneCountInString(a.Name) > 100 {
		return a, errOpenPlatformInvalid
	}
	if in.Permissions != nil {
		a.Permissions = in.Permissions
	}
	err = openPlatformOne(ctx, s.db, `UPDATE open_platform_applications SET name=$3,permissions=$4,version=version+1 WHERE id=$1 AND owner_id=$2 AND status='active' AND version=$5 RETURNING `+openPlatformApplicationFields, []any{id, owner, a.Name, strings.Join(a.Permissions, ","), in.Version}, openPlatformApplicationScan(&a)...)
	if err == errOpenPlatformNotFound {
		err = errOpenPlatformConflict
	}
	return a, err
}

// PlatformOwner 使用受信服务返回的个人映射，拒绝未激活账号。
func (s *OpenPlatform) PlatformOwner(ctx context.Context, external string) (int64, error) {
	var id int64
	if !IsPortalPersonalAccount(external) {
		return 0, errOpenPlatformInvalid
	}
	query := "SELECT id FROM users WHERE external_id=$1 AND status='active' AND role='user' AND deleted_at IS NULL"
	if os.Getenv("SUB2API_UCENTER_ENABLED") == "1" {
		query += " AND EXISTS (SELECT 1 FROM ucenter_user_links l WHERE l.user_id=users.id AND l.external_id=users.external_id AND l.status='active')"
	}
	err := openPlatformOne(ctx, s.db, query, []any{external}, &id)
	if err == errOpenPlatformNotFound {
		return 0, infraerrors.Forbidden("AI_ACCOUNT_AUTHORIZATION_REQUIRED", "请先完成 AI 账号关联")
	}
	return id, err
}

// CheckModelKey 校验本人面板查询的应用密钥，不要求解密旧密钥。
func (s *OpenPlatform) CheckModelKey(ctx context.Context, a OpenPlatformApplication, id int64) error {
	group, e := s.BoundInferenceGroup(ctx, a)
	if e != nil {
		return e
	}
	if (!a.Smart && group == nil) || a.Status != "active" || !slices.Contains(a.Permissions, "inference") {
		return ErrGroupNotAllowed
	}
	var scopes string
	if err := openPlatformOne(ctx, s.db, "SELECT scopes FROM open_platform_keys WHERE id=$1 AND app_id=$2 AND revoked_at IS NULL AND merchant_id IS NULL", []any{id, a.ID}, &scopes); err != nil {
		return err
	}
	if !slices.Contains(strings.Split(scopes, ","), "inference") {
		return ErrGroupNotAllowed
	}
	return nil
}

// StoreRuntimeKey 仅供已签名的店铺授权换码，重复绑定同一应用复用有效密钥。
func (s *OpenPlatform) StoreRuntimeKey(ctx context.Context, owner, app, version int64, store string) (string, error) {
	if store == "" || len(store) > 90 || strings.ContainsAny(store, " \r\n") {
		return "", errOpenPlatformInvalid
	}
	var id int64
	err := s.transact(ctx, func(db *dbent.Client) error {
		var locked int64
		if e := openPlatformOne(ctx, db, `SELECT id FROM open_platform_applications WHERE id=$1 AND owner_id=$2 AND version=$3 AND smart_routing AND status='active' AND 'inference'=ANY(string_to_array(permissions,',')) AND 'app:read'=ANY(string_to_array(permissions,',')) FOR UPDATE`, []any{app, owner, version}, &locked); e != nil {
			return e
		}
		e := openPlatformOne(ctx, db, `SELECT id FROM open_platform_keys WHERE app_id=$1 AND runtime_store=$2 AND revoked_at IS NULL`, []any{app, store}, &id)
		if e != errOpenPlatformNotFound {
			return e
		}
		k, e := issueApplicationKey(ctx, db, app, "OPC "+store, []string{"app:read", "inference", "usage:read", "recharge", "webhook:manage", "merchants:manage"})
		if e != nil {
			return e
		}
		id = k.ID
		_, e = db.ExecContext(ctx, `UPDATE open_platform_keys SET runtime_store=$1 WHERE id=$2`, store, id)
		return e
	})
	if err != nil {
		return "", err
	}
	return s.RevealApplicationKey(ctx, owner, app, id)
}
