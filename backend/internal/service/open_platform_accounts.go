// Copyright (c) 2026 WorkMesh. 保留所有权利。
package service

import (
	"context"
	"database/sql"
	"strings"
	"time"
	"unicode/utf8"

	dbent "github.com/Wei-Shaw/sub2api/ent"
)

type OpenPlatformAccount struct {
	ID             int64  `json:"id"`
	ExternalUserID string `json:"external_user_id"`
	Enabled        bool   `json:"enabled"`
}

type OpenPlatformAccountKey struct {
	ID        int64      `json:"id"`
	Name      string     `json:"name"`
	GroupID   int64      `json:"group_id"`
	Secret    string     `json:"secret,omitempty"`
	RevokedAt *time.Time `json:"revoked_at"`
	CreatedAt time.Time  `json:"created_at"`
}

type OpenPlatformAccountKeyInput struct {
	Name    string `json:"name"`
	GroupID int64  `json:"group_id"`
}

type OpenPlatformAccountInput struct {
	ExternalUserID string                       `json:"external_user_id"`
	APIKey         *OpenPlatformAccountKeyInput `json:"api_key,omitempty"`
}

type OpenPlatformAccountCreated struct {
	OpenPlatformAccount
	APIKey *OpenPlatformAccountKey `json:"api_key,omitempty"`
}

const openPlatformAccountColumns = "id,external_user_id,enabled"
const openPlatformAccountKeyColumns = "id,name,group_id,revoked_at,created_at"

func (a *OpenPlatformAccount) scan() []any {
	return []any{&a.ID, &a.ExternalUserID, &a.Enabled}
}

func (k *OpenPlatformAccountKey) scan() []any {
	return []any{&k.ID, &k.Name, &k.GroupID, &k.RevokedAt, &k.CreatedAt}
}

// 分组绑定沿用后台的用户授权规则，并要求应用已绑定专属积分分组。
const OpenPlatformAccountGroupAccess = `g.is_exclusive AND ` + openPlatformGroupAccess
const openPlatformAccountGroupSource = ` FROM open_platform_applications p
    JOIN users u ON u.id=p.owner_id
    JOIN api_keys r ON r.id=p.inference_key_id AND r.user_id=p.owner_id
    JOIN groups g ON g.id=r.group_id
    WHERE p.id=$1 AND p.mode='merchant' AND p.status='active'
    AND u.status='active' AND u.deleted_at IS NULL
    AND r.status='active' AND r.deleted_at IS NULL AND r.routing_mode='single'
    AND ` + OpenPlatformAccountGroupAccess

func (s *OpenPlatform) AccountGroups(ctx context.Context, appID int64) ([]OpenPlatformInferenceGroup, error) {
	return openPlatformList(ctx, s.db, "SELECT g.id,g.name,g.platform"+openPlatformAccountGroupSource, []any{appID}, func(rows *sql.Rows, g *OpenPlatformInferenceGroup) error {
		return rows.Scan(&g.ID, &g.Name, &g.Platform)
	})
}

func openPlatformCheckAccountGroup(ctx context.Context, db openPlatformSQL, appID, groupID int64) error {
	if groupID <= 0 {
		return errOpenPlatformInvalid
	}
	var allowedID int64
	err := openPlatformOne(ctx, db, "SELECT g.id"+openPlatformAccountGroupSource+" AND g.id=$2", []any{appID, groupID}, &allowedID)
	if err == errOpenPlatformNotFound {
		return ErrGroupNotAllowed
	}
	return err
}

func (s *OpenPlatform) CreateAccount(ctx context.Context, appID int64, input OpenPlatformAccountInput) (OpenPlatformAccountCreated, error) {
	var result OpenPlatformAccountCreated
	if _, err := OpenPlatformExternalID(input.ExternalUserID, ""); err != nil || input.ExternalUserID == "" {
		return result, errOpenPlatformInvalid
	}
	err := s.transact(ctx, func(db *dbent.Client) error {
		var id int64
		if err := openPlatformOne(ctx, db, `SELECT id FROM open_platform_applications
            WHERE id=$1 AND status='active' AND mode='merchant' FOR UPDATE`, []any{appID}, &id); err != nil {
			return err
		}
		if _, err := db.ExecContext(ctx, `INSERT INTO open_platform_merchants(app_id,external_user_id,account_type)
            VALUES($1,$2,'external') ON CONFLICT (app_id,external_user_id) DO NOTHING`, appID, input.ExternalUserID); err != nil {
			return err
		}
		if err := openPlatformOne(ctx, db, "SELECT "+openPlatformAccountColumns+` FROM open_platform_merchants
            WHERE app_id=$1 AND external_user_id=$2 AND account_type='external'`, []any{appID, input.ExternalUserID}, result.scan()...); err != nil {
			if err == errOpenPlatformNotFound {
				return errOpenPlatformConflict
			}
			return err
		}
		if _, err := db.ExecContext(ctx, "INSERT INTO open_platform_wallets(app_id,merchant_id) VALUES($1,$2) ON CONFLICT DO NOTHING", appID, result.ID); err != nil {
			return err
		}
		if input.APIKey == nil {
			return nil
		}
		key, err := issueOpenPlatformAccountKey(ctx, db, appID, result.OpenPlatformAccount, *input.APIKey)
		result.APIKey = &key
		return err
	})
	return result, err
}

func (s *OpenPlatform) Accounts(ctx context.Context, appID, before int64) ([]OpenPlatformAccount, error) {
	return openPlatformList(ctx, s.db, "SELECT "+openPlatformAccountColumns+` FROM open_platform_merchants
        WHERE app_id=$1 AND account_type='external' AND ($2=0 OR id<$2) ORDER BY id DESC LIMIT 100`,
		[]any{appID, before}, func(rows *sql.Rows, a *OpenPlatformAccount) error { return rows.Scan(a.scan()...) })
}

func (s *OpenPlatform) Account(ctx context.Context, appID, accountID int64) (OpenPlatformAccount, error) {
	return openPlatformAccount(ctx, s.db, appID, accountID, false)
}

func openPlatformAccount(ctx context.Context, db openPlatformSQL, appID, accountID int64, lock bool) (OpenPlatformAccount, error) {
	var a OpenPlatformAccount
	query := "SELECT " + openPlatformAccountColumns + " FROM open_platform_merchants WHERE app_id=$1 AND id=$2 AND account_type='external'"
	if lock {
		query += " FOR UPDATE"
	}
	err := openPlatformOne(ctx, db, query, []any{appID, accountID}, a.scan()...)
	return a, err
}

func (s *OpenPlatform) SetAccountEnabled(ctx context.Context, appID, accountID int64, enabled bool) (OpenPlatformAccount, error) {
	var a OpenPlatformAccount
	err := openPlatformOne(ctx, s.db, `UPDATE open_platform_merchants SET enabled=$3
        WHERE app_id=$1 AND id=$2 AND account_type='external' RETURNING `+openPlatformAccountColumns,
		[]any{appID, accountID, enabled}, a.scan()...)
	return a, err
}

func (s *OpenPlatform) IssueAccountKey(ctx context.Context, appID, accountID int64, input OpenPlatformAccountKeyInput) (OpenPlatformAccountKey, error) {
	var key OpenPlatformAccountKey
	err := s.transact(ctx, func(db *dbent.Client) error {
		var id int64
		if err := openPlatformOne(ctx, db, `SELECT id FROM open_platform_applications
            WHERE id=$1 AND status='active' AND mode='merchant' FOR UPDATE`, []any{appID}, &id); err != nil {
			return err
		}
		a, err := openPlatformAccount(ctx, db, appID, accountID, true)
		if err != nil {
			return err
		}
		key, err = issueOpenPlatformAccountKey(ctx, db, appID, a, input)
		return err
	})
	return key, err
}

// 同一账号中的密钥名称用于签发幂等，明文只随首次签发返回。
func issueOpenPlatformAccountKey(ctx context.Context, db openPlatformSQL, appID int64, a OpenPlatformAccount, input OpenPlatformAccountKeyInput) (OpenPlatformAccountKey, error) {
	var key OpenPlatformAccountKey
	name := strings.TrimSpace(input.Name)
	if name == "" || utf8.RuneCountInString(name) > 100 || input.GroupID <= 0 {
		return key, errOpenPlatformInvalid
	}
	if !a.Enabled {
		return key, errOpenPlatformConflict
	}
	if err := openPlatformCheckAccountGroup(ctx, db, appID, input.GroupID); err != nil {
		return key, err
	}
	err := openPlatformOne(ctx, db, "SELECT "+openPlatformAccountKeyColumns+" FROM open_platform_keys WHERE app_id=$1 AND merchant_id=$2 AND name=$3",
		[]any{appID, a.ID, name}, key.scan()...)
	if err != errOpenPlatformNotFound {
		if err == nil && key.GroupID != input.GroupID {
			err = errOpenPlatformConflict
		}
		return key, err
	}
	secret, digest, err := newOpenPlatformSecret()
	if err != nil {
		return key, err
	}
	err = openPlatformOne(ctx, db, `INSERT INTO open_platform_keys(app_id,merchant_id,group_id,name,key_hash,scopes)
        VALUES($1,$2,$3,$4,$5,'inference') RETURNING `+openPlatformAccountKeyColumns,
		[]any{appID, a.ID, input.GroupID, name, digest}, key.scan()...)
	if err == nil {
		key.Secret = secret
	}
	return key, err
}

func (s *OpenPlatform) AccountKeys(ctx context.Context, appID, accountID, before int64) ([]OpenPlatformAccountKey, error) {
	if _, err := s.Account(ctx, appID, accountID); err != nil {
		return nil, err
	}
	return openPlatformList(ctx, s.db, "SELECT "+openPlatformAccountKeyColumns+` FROM open_platform_keys
        WHERE app_id=$1 AND merchant_id=$2 AND ($3=0 OR id<$3) ORDER BY id DESC LIMIT 100`,
		[]any{appID, accountID, before}, func(rows *sql.Rows, k *OpenPlatformAccountKey) error { return rows.Scan(k.scan()...) })
}

func (s *OpenPlatform) UpdateAccountKeyGroup(ctx context.Context, appID, accountID, keyID, groupID int64) (OpenPlatformAccountKey, error) {
	var key OpenPlatformAccountKey
	err := s.transact(ctx, func(db *dbent.Client) error {
		var id int64
		if err := openPlatformOne(ctx, db, `SELECT id FROM open_platform_applications
            WHERE id=$1 AND status='active' AND mode='merchant' FOR UPDATE`, []any{appID}, &id); err != nil {
			return err
		}
		if err := openPlatformCheckAccountGroup(ctx, db, appID, groupID); err != nil {
			return err
		}
		return openPlatformOne(ctx, db, `UPDATE open_platform_keys SET group_id=$4
            WHERE app_id=$1 AND merchant_id=$2 AND id=$3 AND revoked_at IS NULL RETURNING `+openPlatformAccountKeyColumns,
			[]any{appID, accountID, keyID, groupID}, key.scan()...)
	})
	return key, err
}

func (s *OpenPlatform) RevokeAccountKey(ctx context.Context, appID, accountID, keyID int64) error {
	var id int64
	return openPlatformOne(ctx, s.db, `UPDATE open_platform_keys SET revoked_at=COALESCE(revoked_at,now())
        WHERE app_id=$1 AND merchant_id=$2 AND id=$3 RETURNING id`, []any{appID, accountID, keyID}, &id)
}
