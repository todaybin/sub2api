// Copyright (c) 2026 WorkMesh. 保留所有权利。
package service

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/shopspring/decimal"
)

type OpenPlatform struct {
	db *dbent.Client
}

func (s *PaymentService) OpenPlatform() *OpenPlatform {
	if s == nil || s.entClient == nil {
		return nil
	}
	return NewOpenPlatform(s.entClient)
}

func NewOpenPlatform(client *dbent.Client) *OpenPlatform {
	return &OpenPlatform{db: client}
}

var (
	openPlatformNumber      = regexp.MustCompile(`^[A-Za-z0-9_.:-]{1,128}$`)
	errOpenPlatformNotFound = infraerrors.NotFound("OPEN_PLATFORM_NOT_FOUND", "未找到对应的开放平台资源")
	errOpenPlatformInvalid  = infraerrors.BadRequest("OPEN_PLATFORM_INVALID", "开放平台请求参数无效")
	errOpenPlatformConflict = infraerrors.Conflict("OPEN_PLATFORM_CONFLICT", "业务编号已被其他操作使用，或资源状态已变化")
	errOpenPlatformFunds    = infraerrors.BadRequest("INSUFFICIENT_POINTS", "可用积分不足")
)

type OpenPlatformApplication struct {
	HasWallet        bool                   `json:"has_application_wallet"`
	Smart            bool                   `json:"smart_routing"`
	Permissions      ApplicationPermissions `json:"permissions"`
	Version          int64                  `json:"version"`
	MaskedKey        string                 `json:"masked_key"`
	ID               int64                  `json:"id"`
	OwnerID          int64                  `json:"owner_id"`
	Name             string                 `json:"name"`
	Purpose          string                 `json:"purpose"`
	Mode             string                 `json:"mode"`
	InferenceGroupID *int64                 `json:"inference_group_id"`
	InferenceKeyID   *int64                 `json:"inference_key_id"`
	Status           string                 `json:"status"`
	ReviewReason     string                 `json:"review_reason"`
	CreatedAt        time.Time              `json:"created_at"`
}

type OpenPlatformApplicationInput struct {
	Permissions  []string `json:"permissions"`
	SourceClient string   `json:"-"`
	CreationID   string   `json:"-"`
	OwnerID      int64    `json:"owner_id"`
	Name         string   `json:"name"`
	Purpose      string   `json:"purpose"`
	Mode         string   `json:"mode"`
}

type OpenPlatformWallet struct {
	ID        int64  `json:"id"`
	Balance   string `json:"balance"`
	Reserved  string `json:"reserved"`
	Available string `json:"available"`
}

type OpenPlatformKey struct {
	CurrentConcurrency *int       `json:"current_concurrency"`
	RuntimeStore       string     `json:"runtime_store,omitempty"`
	MaskedKey          string     `json:"masked_key"`
	CanReveal          bool       `json:"can_reveal"`
	ID                 int64      `json:"id"`
	Name               string     `json:"name"`
	Scopes             []string   `json:"scopes"`
	Secret             string     `json:"secret,omitempty"`
	RevokedAt          *time.Time `json:"revoked_at"`
	CreatedAt          time.Time  `json:"created_at"`
}

type OpenPlatformMerchant struct {
	ID             int64  `json:"id"`
	UserID         int64  `json:"user_id"`
	InviterID      int64  `json:"inviter_id"`
	ExternalUserID string `json:"external_user_id"`
	Enabled        bool   `json:"enabled"`
}

type OpenPlatformTransfer struct {
	ID       int64              `json:"transfer_id"`
	Number   string             `json:"merchant_transfer_no"`
	Total    OpenPlatformWallet `json:"application_wallet"`
	Merchant OpenPlatformWallet `json:"merchant_wallet"`
}

type openPlatformSQL interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}

func openPlatformOne(ctx context.Context, db openPlatformSQL, query string, args []any, fields ...any) error {
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return fmt.Errorf("查询开放平台资源: %w", err)
	}
	defer func() { _ = rows.Close() }()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return fmt.Errorf("读取开放平台资源: %w", err)
		}
		return errOpenPlatformNotFound
	}
	return rows.Scan(fields...)
}

func openPlatformList[T any](ctx context.Context, db openPlatformSQL, query string, args []any, scan func(*sql.Rows, *T) error) ([]T, error) {
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("查询开放平台列表: %w", err)
	}
	defer func() { _ = rows.Close() }()
	items := make([]T, 0)
	for rows.Next() {
		var item T
		if err := scan(rows, &item); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (s *OpenPlatform) transact(ctx context.Context, action func(*dbent.Client) error) error {
	tx, err := s.db.Tx(ctx)
	if err != nil {
		return fmt.Errorf("建立开放平台事务: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := action(tx.Client()); err != nil {
		return err
	}
	return tx.Commit()
}

const openPlatformApplicationFields = "EXISTS(SELECT 1 FROM open_platform_wallets w WHERE w.app_id=open_platform_applications.id AND w.merchant_id IS NULL),smart_routing,id,owner_id,name,purpose,mode,inference_key_id,status,review_reason,created_at,(SELECT k.group_id FROM api_keys k WHERE k.id=inference_key_id) AS inference_group_id,permissions,version,COALESCE((SELECT masked_key FROM open_platform_keys k WHERE k.app_id=open_platform_applications.id AND k.merchant_id IS NULL AND k.revoked_at IS NULL ORDER BY k.id LIMIT 1),'')"

func openPlatformApplicationScan(a *OpenPlatformApplication) []any {
	return []any{&a.HasWallet, &a.Smart, &a.ID, &a.OwnerID, &a.Name, &a.Purpose, &a.Mode, &a.InferenceKeyID, &a.Status, &a.ReviewReason, &a.CreatedAt, &a.InferenceGroupID, &a.Permissions, &a.Version, &a.MaskedKey}
}

func (s *OpenPlatform) ListApplications(ctx context.Context, ownerID, before int64) ([]OpenPlatformApplication, error) {
	return s.FilterApplications(ctx, ownerID, before, 0)
}

// FilterApplications 按所属用户和应用编号精确过滤，保留原有游标分页。
func (s *OpenPlatform) FilterApplications(ctx context.Context, ownerID, before, appID int64) ([]OpenPlatformApplication, error) {
	return openPlatformList(ctx, s.db, "SELECT "+openPlatformApplicationFields+`
		FROM open_platform_applications WHERE ($1=0 OR owner_id=$1) AND ($2=0 OR id<$2) AND ($3=0 OR id=$3)
		ORDER BY id DESC LIMIT 100`, []any{ownerID, before, appID}, func(rows *sql.Rows, a *OpenPlatformApplication) error {
		return rows.Scan(openPlatformApplicationScan(a)...)
	})
}

func (s *OpenPlatform) Application(ctx context.Context, appID, ownerID int64) (OpenPlatformApplication, error) {
	var a OpenPlatformApplication
	err := openPlatformOne(ctx, s.db, "SELECT "+openPlatformApplicationFields+
		" FROM open_platform_applications WHERE id=$1 AND ($2=0 OR owner_id=$2)", []any{appID, ownerID}, openPlatformApplicationScan(&a)...)
	return a, err
}

func (s *OpenPlatform) CreateApplication(ctx context.Context, input OpenPlatformApplicationInput, admin bool) (OpenPlatformApplication, error) {
	var a OpenPlatformApplication
	input.Name = strings.TrimSpace(input.Name)
	if input.OwnerID <= 0 || input.Name == "" || utf8.RuneCountInString(input.Name) > 100 ||
		utf8.RuneCountInString(input.Purpose) > 500 || (input.Mode != "" && input.Mode != "shared" && input.Mode != "merchant") {
		return a, errOpenPlatformInvalid
	}
	return s.createActive(ctx, input)
}

func (s *OpenPlatform) SetApplicationStatus(ctx context.Context, appID int64, status, reason string) (OpenPlatformApplication, error) {
	var a OpenPlatformApplication
	if !slices.Contains([]string{"active", "disabled", "rejected"}, status) || utf8.RuneCountInString(reason) > 500 {
		return a, errOpenPlatformInvalid
	}
	err := s.transact(ctx, func(db *dbent.Client) error {
		var previous string
		if err := openPlatformOne(ctx, db, "SELECT status FROM open_platform_applications WHERE id=$1 FOR UPDATE", []any{appID}, &previous); err != nil {
			return err
		}
		if err := openPlatformOne(ctx, db, `UPDATE open_platform_applications SET status=$2,review_reason=$3,version=version+1
			WHERE id=$1 AND (status=$2 OR
			 (status='pending' AND $2 IN ('active','rejected')) OR
			 (status IN ('active','disabled') AND $2 IN ('active','disabled')))
			RETURNING `+openPlatformApplicationFields, []any{appID, status, reason}, openPlatformApplicationScan(&a)...); err != nil {
			return err
		}
		if status == "active" && previous == "pending" {
			return initializeApplication(ctx, db, appID)
		}
		if status == "active" && !a.Smart {
			_, err := db.ExecContext(ctx, "INSERT INTO open_platform_wallets(app_id) VALUES($1) ON CONFLICT DO NOTHING", appID)
			return err
		}
		return nil
	})
	return a, err
}

func (s *OpenPlatform) IssueKey(ctx context.Context, appID int64, name string, scopes []string) (OpenPlatformKey, error) {
	var key OpenPlatformKey
	key, err := issueApplicationKey(ctx, s.db, appID, name, scopes)
	return key, err
}

func (s *OpenPlatform) ListKeys(ctx context.Context, appID, before int64) ([]OpenPlatformKey, error) {
	return openPlatformList(ctx, s.db, `SELECT id,name,scopes,revoked_at,created_at,masked_key,runtime_store,(secret_ciphertext IS NOT NULL AND revoked_at IS NULL) FROM open_platform_keys
		WHERE app_id=$1 AND merchant_id IS NULL AND ($2=0 OR id<$2) ORDER BY id DESC LIMIT 100`, []any{appID, before}, func(rows *sql.Rows, key *OpenPlatformKey) error {
		var scopes string
		err := rows.Scan(&key.ID, &key.Name, &scopes, &key.RevokedAt, &key.CreatedAt, &key.MaskedKey, &key.RuntimeStore, &key.CanReveal)
		key.Scopes = strings.Split(scopes, ",")
		return err
	})
}

func (s *OpenPlatform) RevokeKey(ctx context.Context, appID, keyID int64) error {
	var id int64
	return openPlatformOne(ctx, s.db, `UPDATE open_platform_keys SET revoked_at=COALESCE(revoked_at,now()),secret_ciphertext=NULL
		WHERE id=$1 AND app_id=$2 AND merchant_id IS NULL RETURNING id`, []any{keyID, appID}, &id)
}

func newOpenPlatformSecret() (string, string, error) {
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", "", err
	}
	secret := "opk_" + hex.EncodeToString(raw[:])
	return secret, openPlatformSecretHash(secret), nil
}

func openPlatformSecretHash(secret string) string {
	digest := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(digest[:])
}

type openPlatformCredential struct {
	id, appID           int64
	merchantID, groupID *int64
}

func (s *OpenPlatform) authenticateKey(ctx context.Context, secret, scope string, allowAccountKey bool) (openPlatformCredential, error) {
	var key openPlatformCredential
	invalid := infraerrors.Unauthorized("OPEN_PLATFORM_KEY_INVALID", "开放平台密钥无效")
	if !IsOpenPlatformKey(secret) {
		return key, invalid
	}
	var scopes, permissions string
	err := openPlatformOne(ctx, s.db, `SELECT k.id,k.app_id,k.merchant_id,k.group_id,k.scopes,a.permissions FROM open_platform_keys k
        JOIN open_platform_applications a ON a.id=k.app_id JOIN users u ON u.id=a.owner_id
        WHERE k.key_hash=$1 AND k.revoked_at IS NULL AND a.status='active' AND u.deleted_at IS NULL AND u.status='active'
        AND ($2 OR k.merchant_id IS NULL)`, []any{openPlatformSecretHash(secret), allowAccountKey},
		&key.id, &key.appID, &key.merchantID, &key.groupID, &scopes, &permissions)
	if err == errOpenPlatformNotFound {
		return key, invalid
	}
	if err != nil {
		return key, err
	}
	required := scope
	if scope == "owner:allocate" {
		required = "points:transfer"
	}
	if !slices.Contains(strings.Split(scopes, ","), scope) || !slices.Contains(strings.Split(permissions, ","), required) {
		return key, infraerrors.Forbidden("OPEN_PLATFORM_SCOPE_REQUIRED", "密钥未获得接口权限")
	}
	return key, nil
}

func (s *OpenPlatform) Authenticate(ctx context.Context, secret, scope string) (OpenPlatformApplication, error) {
	key, err := s.authenticateKey(ctx, secret, scope, false)
	if err != nil {
		return OpenPlatformApplication{}, err
	}
	return s.Application(ctx, key.appID, 0)
}

// OpenPlatformExternalID 只解码一次并保留原始 Unicode 字符串。
func OpenPlatformExternalID(value, encoding string) (string, error) {
	if len(value) > 1536 || (encoding != "" && encoding != "percent-utf8") {
		return "", errOpenPlatformInvalid
	}
	if encoding == "percent-utf8" {
		decoded, err := url.PathUnescape(value)
		if err != nil {
			return "", errOpenPlatformInvalid
		}
		value = decoded
	}
	if !utf8.ValidString(value) || utf8.RuneCountInString(value) > 128 || strings.IndexFunc(value, unicode.IsControl) >= 0 {
		return "", errOpenPlatformInvalid
	}
	return value, nil
}

func (s *OpenPlatform) BindMerchant(ctx context.Context, appID, userID int64, external string) (OpenPlatformMerchant, error) {
	var merchant OpenPlatformMerchant
	if _, err := OpenPlatformExternalID(external, ""); err != nil || external == "" || userID <= 0 {
		return merchant, errOpenPlatformInvalid
	}
	err := s.transact(ctx, func(db *dbent.Client) error {
		var ownerID int64
		if err := openPlatformOne(ctx, db, `SELECT a.owner_id FROM open_platform_applications a
			JOIN user_affiliates f ON f.user_id=$2 AND f.inviter_id=a.owner_id
			JOIN users u ON u.id=f.user_id AND u.status='active' AND u.deleted_at IS NULL
			WHERE a.id=$1 AND a.status='active' AND a.mode='merchant' FOR UPDATE OF a`, []any{appID, userID}, &ownerID); err != nil {
			return err
		}
		if _, err := db.ExecContext(ctx, `INSERT INTO open_platform_merchants(app_id,user_id,inviter_id,external_user_id)
			VALUES($1,$2,$3,$4) ON CONFLICT DO NOTHING`, appID, userID, ownerID, external); err != nil {
			return err
		}
		if err := openPlatformOne(ctx, db, `SELECT id,user_id,inviter_id,external_user_id,enabled FROM open_platform_merchants
			WHERE app_id=$1 AND user_id=$2 AND external_user_id=$3`, []any{appID, userID, external},
			&merchant.ID, &merchant.UserID, &merchant.InviterID, &merchant.ExternalUserID, &merchant.Enabled); err != nil {
			if err == errOpenPlatformNotFound {
				return errOpenPlatformConflict
			}
			return err
		}
		_, err := db.ExecContext(ctx, "INSERT INTO open_platform_wallets(app_id,merchant_id) VALUES($1,$2) ON CONFLICT DO NOTHING", appID, merchant.ID)
		return err
	})
	return merchant, err
}

func (s *OpenPlatform) Merchants(ctx context.Context, appID, before int64) ([]OpenPlatformMerchant, error) {
	return openPlatformList(ctx, s.db, `SELECT id,user_id,inviter_id,external_user_id,enabled FROM open_platform_merchants
		WHERE app_id=$1 AND account_type='linked_user' AND ($2=0 OR id<$2) ORDER BY id DESC LIMIT 100`, []any{appID, before}, func(rows *sql.Rows, m *OpenPlatformMerchant) error {
		return rows.Scan(&m.ID, &m.UserID, &m.InviterID, &m.ExternalUserID, &m.Enabled)
	})
}

func (s *OpenPlatform) Merchant(ctx context.Context, appID, merchantID int64, enabled *bool) (OpenPlatformMerchant, error) {
	var m OpenPlatformMerchant
	query := "SELECT id,user_id,inviter_id,external_user_id,enabled FROM open_platform_merchants WHERE app_id=$1 AND id=$2 AND account_type='linked_user'"
	args := []any{appID, merchantID}
	if enabled != nil {
		query = "UPDATE open_platform_merchants SET enabled=$3 WHERE app_id=$1 AND id=$2 AND account_type='linked_user' RETURNING id,user_id,inviter_id,external_user_id,enabled"
		args = append(args, *enabled)
	}
	err := openPlatformOne(ctx, s.db, query, args, &m.ID, &m.UserID, &m.InviterID, &m.ExternalUserID, &m.Enabled)
	return m, err
}

func openPlatformWallet(ctx context.Context, db openPlatformSQL, appID, merchantID int64, lock bool) (OpenPlatformWallet, error) {
	var w OpenPlatformWallet
	query := `SELECT id,balance::text,reserved::text,(balance-reserved)::text
		FROM open_platform_wallets WHERE app_id=$1 AND merchant_id IS NOT DISTINCT FROM NULLIF($2::bigint,0)`
	if lock {
		query += " FOR UPDATE"
	}
	err := openPlatformOne(ctx, db, query, []any{appID, merchantID}, &w.ID, &w.Balance, &w.Reserved, &w.Available)
	return w, err
}

func (s *OpenPlatform) Wallet(ctx context.Context, appID, merchantID int64) (OpenPlatformWallet, error) {
	return openPlatformWallet(ctx, s.db, appID, merchantID, false)
}

func openPlatformPositive(value string, scale int32) (decimal.Decimal, error) {
	if len(value) > 30 || strings.ContainsAny(value, "eE") {
		return decimal.Zero, errOpenPlatformInvalid
	}
	n, err := decimal.NewFromString(value)
	if err != nil || !n.IsPositive() || n.Exponent() < -scale || n.GreaterThan(decimal.New(1, 14)) {
		return decimal.Zero, errOpenPlatformInvalid
	}
	return n, nil
}

func openPlatformLedgerChange(ctx context.Context, db openPlatformSQL, appID, walletID int64, kind, ref string, amount decimal.Decimal) error {
	var balance string
	err := openPlatformOne(ctx, db, `UPDATE open_platform_wallets SET balance=balance+$3::numeric
		WHERE app_id=$1 AND id=$2 AND balance+$3::numeric>=reserved RETURNING balance::text`,
		[]any{appID, walletID, amount.String()}, &balance)
	if err == errOpenPlatformNotFound {
		return errOpenPlatformFunds
	}
	if err != nil {
		return err
	}
	_, err = db.ExecContext(ctx, `INSERT INTO open_platform_ledger(app_id,wallet_id,kind,reference_id,amount,balance_after)
		VALUES($1,$2,$3,$4,$5::numeric,$6::numeric)`, appID, walletID, kind, ref, amount.String(), balance)
	return err
}

func (s *OpenPlatform) Transfer(ctx context.Context, appID, merchantID int64, direction, number, value string) (OpenPlatformTransfer, error) {
	result := OpenPlatformTransfer{Number: number}
	amount, err := openPlatformPositive(value, 8)
	if err != nil || !openPlatformNumber.MatchString(number) || (direction != "allocate" && direction != "reclaim") {
		return result, errOpenPlatformInvalid
	}
	err = s.transact(ctx, func(db *dbent.Client) error {
		var status, mode string
		if err := openPlatformOne(ctx, db, `SELECT status,mode FROM open_platform_applications WHERE id=$1 FOR UPDATE`,
			[]any{appID}, &status, &mode); err != nil {
			return err
		}
		var stored []byte
		var storedMerchant int64
		var storedDirection, storedAmount string
		err := openPlatformOne(ctx, db, `SELECT merchant_id,direction,amount::text,result FROM open_platform_transfers
			WHERE app_id=$1 AND merchant_transfer_no=$2`, []any{appID, number}, &storedMerchant, &storedDirection, &storedAmount, &stored)
		if err == nil {
			oldAmount, _ := decimal.NewFromString(storedAmount)
			if storedMerchant != merchantID || storedDirection != direction || !oldAmount.Equal(amount) {
				return errOpenPlatformConflict
			}
			return json.Unmarshal(stored, &result)
		}
		if err != errOpenPlatformNotFound {
			return err
		}
		if status != "active" || mode != "merchant" {
			return errOpenPlatformConflict
		}
		var enabled bool
		if err := openPlatformOne(ctx, db, `SELECT enabled FROM open_platform_merchants WHERE app_id=$1 AND id=$2 FOR UPDATE`,
			[]any{appID, merchantID}, &enabled); err != nil {
			return err
		}
		if direction == "allocate" && !enabled {
			return errOpenPlatformConflict
		}
		total, err := openPlatformWallet(ctx, db, appID, 0, true)
		if err != nil {
			return err
		}
		merchant, err := openPlatformWallet(ctx, db, appID, merchantID, true)
		if err != nil {
			return err
		}
		if err := openPlatformOne(ctx, db, `INSERT INTO open_platform_transfers(app_id,merchant_id,merchant_transfer_no,direction,amount)
			VALUES($1,$2,$3,$4,$5::numeric) RETURNING id`, []any{appID, merchantID, number, direction, amount.String()}, &result.ID); err != nil {
			return err
		}
		totalChange := amount
		if direction == "allocate" {
			totalChange = amount.Neg()
		}
		ref := fmt.Sprint(result.ID)
		if err := openPlatformLedgerChange(ctx, db, appID, total.ID, direction, ref, totalChange); err != nil {
			return err
		}
		if err := openPlatformLedgerChange(ctx, db, appID, merchant.ID, direction, ref, totalChange.Neg()); err != nil {
			return err
		}
		result.Total, err = openPlatformWallet(ctx, db, appID, 0, false)
		if err != nil {
			return err
		}
		result.Merchant, err = openPlatformWallet(ctx, db, appID, merchantID, false)
		if err != nil {
			return err
		}
		body, err := json.Marshal(result)
		if err != nil {
			return err
		}
		_, err = db.ExecContext(ctx, "UPDATE open_platform_transfers SET result=$2::jsonb WHERE id=$1", result.ID, string(body))
		return err
	})
	return result, err
}

type OpenPlatformLedgerEntry struct {
	ID           int64     `json:"id"`
	Kind         string    `json:"kind"`
	ReferenceID  string    `json:"reference_id"`
	Amount       string    `json:"amount"`
	BalanceAfter string    `json:"balance_after"`
	CreatedAt    time.Time `json:"created_at"`
}

func (s *OpenPlatform) Ledger(ctx context.Context, appID, merchantID, before int64) ([]OpenPlatformLedgerEntry, error) {
	w, err := s.Wallet(ctx, appID, merchantID)
	if err != nil {
		return nil, err
	}
	return openPlatformList(ctx, s.db, `SELECT id,kind,reference_id,amount::text,balance_after::text,created_at FROM open_platform_ledger
		WHERE app_id=$1 AND wallet_id=$2 AND ($3=0 OR id<$3) ORDER BY id DESC LIMIT 100`,
		[]any{appID, w.ID, before}, func(rows *sql.Rows, e *OpenPlatformLedgerEntry) error {
			return rows.Scan(&e.ID, &e.Kind, &e.ReferenceID, &e.Amount, &e.BalanceAfter, &e.CreatedAt)
		})
}
