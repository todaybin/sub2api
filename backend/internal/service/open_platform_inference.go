// Copyright (c) 2026 WorkMesh. 保留所有权利。
package service

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	dbent "github.com/Wei-Shaw/sub2api/ent"

	"github.com/Wei-Shaw/sub2api/internal/service/speech"
	"math"
	"strings"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/shopspring/decimal"
)

type OpenPlatformBillingScope struct {
	Smart             bool   `json:"smart,omitempty"`
	OwnerBilling      bool   `json:"owner_billing,omitempty"`
	GrantID           int64  `json:"grant_id,omitempty"`
	ExternalRequestID string `json:"external_request_id,omitempty"`
	AppKeyID          int64  `json:"app_key_id"`
	AppID             int64  `json:"app_id"`
	OwnerID           int64  `json:"owner_id"`
	WalletID          int64  `json:"wallet_id"`
	ExternalUserID    string `json:"external_user_id"`
	AccountGroupID    int64  `json:"account_group_id,omitempty"`
}

type openPlatformBillingKey struct{}

func WithOpenPlatformBilling(ctx context.Context, scope OpenPlatformBillingScope) context.Context {
	return context.WithValue(ctx, openPlatformBillingKey{}, scope)
}

// 账号结算仍保留应用身份，不进入应用积分预扣及钱包流水。
func OpenPlatformBillingFromContext(ctx context.Context) (OpenPlatformBillingScope, bool) {
	scope, ok := OpenPlatformRouteFromContext(ctx)
	if scope.OwnerBilling {
		return OpenPlatformBillingScope{}, false
	}
	return scope, ok
}
func OpenPlatformRouteFromContext(ctx context.Context) (OpenPlatformBillingScope, bool) {
	scope, ok := ctx.Value(openPlatformBillingKey{}).(OpenPlatformBillingScope)
	return scope, ok
}

type OpenPlatformInferenceGroup struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	Platform string `json:"platform"`
}

const openPlatformGroupAccess = `g.status='active' AND g.deleted_at IS NULL AND g.allow_points_billing
 AND g.subscription_type='standard' AND g.is_exclusive AND u.status='active' AND u.deleted_at IS NULL
 AND EXISTS(SELECT 1 FROM user_allowed_groups a WHERE a.group_id=g.id AND a.user_id=u.id)`

func (s *OpenPlatform) InferenceGroups(ctx context.Context, appID int64) ([]OpenPlatformInferenceGroup, error) {
	return openPlatformList(ctx, s.db, "SELECT g.id,g.name,g.platform FROM groups g JOIN open_platform_applications p ON p.id=$1 JOIN users u ON u.id=p.owner_id WHERE "+openPlatformGroupAccess+" ORDER BY g.id LIMIT 500", []any{appID}, func(rows *sql.Rows, g *OpenPlatformInferenceGroup) error {
		return rows.Scan(&g.ID, &g.Name, &g.Platform)
	})
}

func (s *OpenPlatform) BoundInferenceGroup(ctx context.Context, app OpenPlatformApplication) (*OpenPlatformInferenceGroup, error) {
	if app.InferenceGroupID == nil {
		return nil, nil
	}
	var group OpenPlatformInferenceGroup
	err := openPlatformOne(ctx, s.db, "SELECT g.id,g.name,g.platform FROM groups g JOIN users u ON u.id=$2 WHERE g.id=$1 AND "+openPlatformGroupAccess, []any{*app.InferenceGroupID, app.OwnerID}, &group.ID, &group.Name, &group.Platform)
	if err == errOpenPlatformNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &group, nil
}

func (s *OpenPlatform) SetInferenceGroup(ctx context.Context, appID, groupID int64) error {
	return s.transact(ctx, func(db *dbent.Client) error { return bindInferenceGroup(ctx, db, appID, groupID) })
}
func initializeSmartRoute(ctx context.Context, db *dbent.Client, id, owner int64) error {
	var random [32]byte
	if _, err := rand.Read(random[:]); err != nil {
		return err
	}
	key, err := db.APIKey.Create().SetUserID(owner).SetRoutingMode("smart").SetRoutingStrategy("auto").SetName(fmt.Sprintf("应用 %d", id)).SetKey("opa_" + hex.EncodeToString(random[:])).Save(ctx)
	if err != nil {
		return err
	}
	_, err = db.ExecContext(ctx, "UPDATE open_platform_applications SET inference_key_id=$2 WHERE id=$1", id, key.ID)
	return err
}

func bindInferenceGroup(ctx context.Context, db *dbent.Client, appID, groupID int64) error {
	var ownerID int64
	var keyID *int64
	err := openPlatformOne(ctx, db, "SELECT p.owner_id,p.inference_key_id FROM open_platform_applications p JOIN users u ON u.id=p.owner_id JOIN groups g ON g.id=$2 WHERE p.id=$1 AND NOT p.smart_routing AND p.status='active' AND "+openPlatformGroupAccess+" FOR UPDATE OF p", []any{appID, groupID}, &ownerID, &keyID)
	if err != nil {
		return err
	}
	if keyID == nil {
		var random [32]byte
		if _, err = rand.Read(random[:]); err != nil {
			return err
		}
		key, err := db.APIKey.Create().SetUserID(ownerID).SetGroupID(groupID).SetName(fmt.Sprintf("应用 %d", appID)).SetKey("opa_" + hex.EncodeToString(random[:])).Save(ctx)
		if err != nil {
			return err
		}
		_, err = db.ExecContext(ctx, "UPDATE open_platform_applications SET inference_key_id=$2 WHERE id=$1", appID, key.ID)
		return err
	}
	_, err = db.APIKey.UpdateOneID(*keyID).SetGroupID(groupID).SetRoutingMode("single").SetStatus("active").Save(ctx)
	return err
}

// AccountInferenceIdentity is restricted to the application backend. A catalog
// lookup has no spendable wallet, even if the route is later reused by mistake.
func (s *OpenPlatform) AccountInferenceIdentity(ctx context.Context, secret, external string, catalog bool) (int64, OpenPlatformBillingScope, error) {
	var scope OpenPlatformBillingScope
	key, err := s.authenticateKey(ctx, secret, "inference", false)
	if err != nil {
		return 0, scope, err
	}
	app, err := s.Authenticate(ctx, secret, "merchants:manage")
	if err != nil {
		return 0, scope, err
	}
	if app.Mode != "merchant" || (!app.Smart && app.InferenceGroupID == nil) || app.InferenceKeyID == nil || app.ID != key.appID {
		return 0, scope, errOpenPlatformInvalid
	}
	scope = OpenPlatformBillingScope{AppID: app.ID, AppKeyID: key.id, OwnerID: app.OwnerID, Smart: app.Smart, ExternalUserID: external}
	if !app.Smart {
		if group, e := s.BoundInferenceGroup(ctx, app); e != nil || group == nil {
			return 0, scope, ErrGroupNotAllowed
		}
		if err = openPlatformCheckAccountGroup(ctx, s.db, app.ID, *app.InferenceGroupID); err != nil {
			return 0, scope, err
		}
		scope.AccountGroupID = *app.InferenceGroupID
	}
	if !catalog {
		if external == "" {
			return 0, scope, errOpenPlatformInvalid
		}
		err = openPlatformOne(ctx, s.db, `SELECT w.id FROM open_platform_merchants m JOIN open_platform_wallets w ON w.app_id=m.app_id AND w.merchant_id=m.id WHERE m.app_id=$1 AND m.external_user_id=$2 AND m.enabled AND m.account_type='external'
        AND NOT EXISTS (SELECT 1 FROM open_platform_wallet_grants g WHERE g.app_id=m.app_id AND g.merchant_id=m.id)`, []any{app.ID, external}, &scope.WalletID)
	}
	return *app.InferenceKeyID, scope, err
}

func (s *OpenPlatform) InferenceIdentity(ctx context.Context, secret, external string) (int64, OpenPlatformBillingScope, error) {
	var scope OpenPlatformBillingScope
	credential, err := s.authenticateKey(ctx, secret, "inference", true)
	if err != nil {
		return 0, scope, err
	}
	app, err := s.Application(ctx, credential.appID, 0)
	if err != nil {
		return 0, scope, err
	}
	if app.Smart {
		if app.InferenceKeyID == nil || credential.merchantID != nil {
			return 0, scope, ErrGroupNotAllowed
		}
		return *app.InferenceKeyID, OpenPlatformBillingScope{AppID: app.ID, AppKeyID: credential.id, OwnerID: app.OwnerID, ExternalUserID: external, Smart: true, OwnerBilling: true}, nil
	}
	group, err := s.BoundInferenceGroup(ctx, app)
	if err != nil {
		return 0, scope, err
	}
	if app.InferenceKeyID != nil && group == nil {
		return 0, scope, ErrGroupNotAllowed
	}
	if app.InferenceKeyID == nil || group == nil {
		return 0, scope, infraerrors.Forbidden("OPEN_PLATFORM_ROUTE_REQUIRED", "应用尚未配置模型分组")
	}
	var merchantID, accountGroupID int64
	switch {
	case credential.merchantID != nil:
		if credential.groupID == nil || app.Mode != "merchant" {
			return 0, scope, errOpenPlatformNotFound
		}
		merchantID, accountGroupID = *credential.merchantID, *credential.groupID
		a, err := s.Account(ctx, app.ID, merchantID)
		if err != nil {
			return 0, scope, err
		}
		if !a.Enabled || (external != "" && external != a.ExternalUserID) {
			return 0, scope, errOpenPlatformNotFound
		}
		if err := openPlatformCheckAccountGroup(ctx, s.db, app.ID, accountGroupID); err != nil {
			return 0, scope, err
		}
		var delegated bool
		if err := openPlatformOne(ctx, s.db, "SELECT EXISTS(SELECT 1 FROM open_platform_wallet_grants WHERE app_id=$1 AND merchant_id=$2)", []any{app.ID, merchantID}, &delegated); err != nil {
			return 0, scope, err
		}
		if delegated {
			return 0, scope, errOpenPlatformNotFound
		}
		external = a.ExternalUserID
	case app.Mode == "merchant":
		err = openPlatformOne(ctx, s.db, `SELECT m.id FROM open_platform_merchants m JOIN users u ON u.id=m.user_id
            WHERE m.app_id=$1 AND m.external_user_id=$2 AND m.enabled AND m.account_type='linked_user'
            AND u.status='active' AND u.deleted_at IS NULL`, []any{app.ID, external}, &merchantID)
		if err != nil {
			return 0, scope, err
		}
	}
	wallet, err := s.Wallet(ctx, app.ID, merchantID)
	return *app.InferenceKeyID, OpenPlatformBillingScope{
		AppKeyID: credential.id, AppID: app.ID, OwnerID: app.OwnerID, WalletID: wallet.ID,
		ExternalUserID: external, AccountGroupID: group.ID,
	}, err
}

// AllowsRouteKey 在装载内部路由密钥后再次匹配账号 Key 的分组。
func (s OpenPlatformBillingScope) AllowsRouteKey(key *APIKey) bool {
	if key == nil {
		return false
	}
	if s.Smart {
		return key.UserID == s.OwnerID && key.RoutingMode == "smart" && key.RoutingStrategy == "auto" && key.GroupID == nil
	}
	if key.UserID != s.OwnerID || key.RoutingMode != "single" || key.Group == nil ||
		!key.Group.AllowPointsBilling || key.Group.IsSubscriptionType() {
		return false
	}
	return key.Group.IsExclusive && key.Group.ID == s.AccountGroupID
}

type OpenPlatformUsage struct {
	ID             int64           `json:"usage_id"`
	WalletType     string          `json:"wallet_type"`
	MerchantID     *int64          `json:"merchant_id,omitempty"`
	ExternalUserID *string         `json:"external_user_id"`
	RequestID      string          `json:"request_id"`
	Model          string          `json:"model"`
	InputTokens    int             `json:"input_tokens"`
	OutputTokens   int             `json:"output_tokens"`
	Points         string          `json:"points"`
	MediaType      string          `json:"media_type"`
	ImageCount     int             `json:"image_count"`
	Metadata       json.RawMessage `json:"metadata"`
	CreatedAt      time.Time       `json:"settled_at"`
}

func OpenPlatformSettleUsage(ctx context.Context, db openPlatformSQL, cmd *UsageBillingCommand, appID, walletID int64, external string, hold, points float64) error {
	if math.IsNaN(points) || math.IsInf(points, 0) || points < 0 {
		return ErrUsageBillingRequestConflict
	}
	amount := decimal.NewFromFloat(points).Round(8)
	held := decimal.NewFromFloat(hold).Round(8)
	var id int64
	var merchantID *int64
	if err := openPlatformOne(ctx, db, `UPDATE open_platform_wallets SET reserved=reserved-$3::numeric
		WHERE app_id=$1 AND id=$2 AND reserved >= $3::numeric AND balance-reserved+$3::numeric >= $4::numeric
		RETURNING id,merchant_id`, []any{appID, walletID, held.String(), amount.String()}, &id, &merchantID); err != nil {
		if err == errOpenPlatformNotFound {
			return ErrInsufficientPoints
		}
		return err
	}
	if cmd.PointsReservationID != "" {
		var grant *int64
		e := openPlatformOne(ctx, db, "SELECT wallet_grant_id FROM points_reservations WHERE id=$1", []any{cmd.PointsReservationID}, &grant)
		if e != nil && e != errOpenPlatformNotFound {
			return e
		}
		if grant != nil {
			var updated int64
			e = openPlatformOne(ctx, db, `UPDATE open_platform_wallet_grants SET spent=spent+$2::numeric WHERE id=$1 AND app_id=$3 AND merchant_id=$4
        AND cap-spent >= $2::numeric + (SELECT COALESCE(SUM(amount),0) FROM points_reservations WHERE wallet_grant_id=$1 AND state IN ('active','pending') AND id<>$5)
        RETURNING id`, []any{*grant, amount.String(), appID, merchantID, cmd.PointsReservationID}, &updated)
			if e == errOpenPlatformNotFound {
				return ErrInsufficientPoints
			}
			if e != nil {
				return e
			}
		}
	}
	if err := openPlatformLedgerChange(ctx, db, appID, walletID, "usage", cmd.PointsReservationID, amount.Neg()); err != nil {
		return err
	}
	metadata, err := openPlatformUsageMetadata(ctx, db, cmd)
	if err != nil {
		return err
	}
	row := OpenPlatformUsage{WalletType: openPlatformWalletType(merchantID), MerchantID: merchantID, MediaType: cmd.MediaType, ImageCount: cmd.ImageCount, Metadata: metadata, RequestID: cmd.RequestID, Model: cmd.Model, InputTokens: cmd.InputTokens, OutputTokens: cmd.OutputTokens, Points: amount.StringFixed(8)}
	err = openPlatformOne(ctx, db, `INSERT INTO open_platform_usage(app_id,wallet_id,external_user_id,request_id,model,input_tokens,output_tokens,points,media_type,image_count,metadata)
		VALUES($1,$2,NULLIF($3,''),$4,$5,$6,$7,$8::numeric,$9,$10,$11::jsonb) RETURNING id,external_user_id,created_at`,
		[]any{appID, walletID, external, cmd.RequestID, cmd.Model, cmd.InputTokens, cmd.OutputTokens, amount.String(), cmd.MediaType, cmd.ImageCount, string(metadata)}, &row.ID, &row.ExternalUserID, &row.CreatedAt)
	if err != nil {
		return err
	}
	return openPlatformAppendEvent(ctx, db, appID, "usage.settled", row)
}

// 账单只保存计量元数据，不保存文本或音频正文。
func openPlatformUsageMetadata(ctx context.Context, db openPlatformSQL, cmd *UsageBillingCommand) (json.RawMessage, error) {
	fields := map[string]any{
		"cache_creation_tokens": cmd.CacheCreationTokens,
		"cache_read_tokens":     cmd.CacheReadTokens,
	}
	for name, value := range cmd.MediaMetadata {
		fields[name] = value
	}
	delete(fields, "external_request_id")
	if cmd.PointsReservationID != "" {
		var reference string
		err := openPlatformOne(ctx, db, "SELECT external_request_id FROM points_reservations WHERE id=$1 AND external_request_id IS NOT NULL", []any{cmd.PointsReservationID}, &reference)
		if err != nil && err != errOpenPlatformNotFound {
			return nil, err
		}
		if reference != "" {
			fields["external_request_id"] = reference
		}
	}
	if cmd.MediaType == "audio" {
		var session, unit string
		var quantity, prior float64
		var raw []byte
		err := openPlatformOne(ctx, db, `SELECT m.session_id,m.unit,m.quantity,s.model,
		 COALESCE((SELECT sum(p.quantity) FROM speech_meter_segments p WHERE p.session_id=m.session_id AND p.id<m.id AND p.state='settled'),0)
		 FROM speech_meter_segments m JOIN speech_sessions s ON s.id=m.session_id
		 WHERE m.id=$1 AND m.reservation_id=$2`,
			[]any{cmd.RequestID, cmd.PointsReservationID}, &session, &unit, &quantity, &raw, &prior)
		if err != nil && err != errOpenPlatformNotFound {
			return nil, err
		}
		if err == nil {
			var model speech.Model
			if err := json.Unmarshal(raw, &model); err != nil {
				return nil, err
			}
			fields["session_id"], fields["quantity"], fields["unit"] = session, quantity, unit
			fields["feature"], fields["mode"], fields["provider"] = model.Kind, model.EffectiveMode(), model.Provider
			fields["price_version"] = model.Version
			if model.DurationPricing() {
				fields["actual_seconds"] = quantity
				fields["billable_seconds"] = QuantizeUsageBillingAmount(model.BillableSeconds(prior+quantity) - model.BillableSeconds(prior))
				fields["points_per_minute"], fields["minimum_billable_seconds"] = model.PointsPerMinute, model.MinimumSeconds()
			}
		}
	}
	return json.Marshal(fields)
}

func (s *OpenPlatform) Usage(ctx context.Context, appID, id, before int64, external, model string, from, to *time.Time, wallets ...int64) ([]OpenPlatformUsage, error) {
	var wallet int64
	if len(wallets) > 0 {
		wallet = wallets[0]
	}
	return openPlatformList(ctx, s.db, `SELECT x.id,external_user_id,request_id,model,input_tokens,output_tokens,points::text,x.created_at,media_type,image_count,metadata,w.merchant_id,x.wallet_id IS NULL
		FROM open_platform_usage x LEFT JOIN open_platform_wallets w ON w.app_id=x.app_id AND w.id=x.wallet_id
		WHERE x.app_id=$1 AND ($2=0 OR x.id=$2) AND ($3=0 OR x.id<$3)
		AND ($4='' OR external_user_id=$4) AND ($5='' OR model=$5)
		AND ($6::timestamptz IS NULL OR x.created_at >= $6) AND ($7::timestamptz IS NULL OR x.created_at < $7)
		AND ($8=0 OR x.wallet_id=$8 OR ($8=-1 AND x.wallet_id IS NULL)) ORDER BY x.id DESC LIMIT 100`, []any{appID, id, before, external, model, from, to, wallet}, func(rows *sql.Rows, u *OpenPlatformUsage) error {
		var owner bool
		err := rows.Scan(&u.ID, &u.ExternalUserID, &u.RequestID, &u.Model, &u.InputTokens, &u.OutputTokens, &u.Points, &u.CreatedAt, &u.MediaType, &u.ImageCount, &u.Metadata, &u.MerchantID, &owner)
		u.WalletType = openPlatformWalletType(u.MerchantID)
		if owner {
			u.WalletType = "owner"
		}
		return err
	})
}

func openPlatformWalletType(merchantID *int64) string {
	if merchantID != nil {
		return "merchant"
	}
	return "application"
}

type OpenPlatformUsageSummary struct {
	Requests     int64  `json:"requests"`
	InputTokens  int64  `json:"input_tokens"`
	OutputTokens int64  `json:"output_tokens"`
	Points       string `json:"points"`
}

func (s *OpenPlatform) UsageSummary(ctx context.Context, appID int64, external, model string, from, to *time.Time, wallets ...int64) (OpenPlatformUsageSummary, error) {
	var summary OpenPlatformUsageSummary
	var wallet int64
	if len(wallets) > 0 {
		wallet = wallets[0]
	}
	err := openPlatformOne(ctx, s.db, `SELECT count(*),COALESCE(sum(input_tokens),0),COALESCE(sum(output_tokens),0),COALESCE(sum(points),0)::text
		FROM open_platform_usage WHERE app_id=$1 AND ($2='' OR external_user_id=$2) AND ($3='' OR model=$3)
		AND ($4::timestamptz IS NULL OR created_at >= $4) AND ($5::timestamptz IS NULL OR created_at < $5) AND ($6=0 OR wallet_id=$6 OR ($6=-1 AND wallet_id IS NULL))`,
		[]any{appID, external, model, from, to, wallet}, &summary.Requests, &summary.InputTokens, &summary.OutputTokens, &summary.Points)
	return summary, err
}

func IsOpenPlatformKey(secret string) bool {
	return len(secret) == 68 && strings.HasPrefix(secret, "opk_")
}

// RecordOwnerUsage 与个人扣款同事务提交，只发布当前应用自身的脱敏用量。
func RecordOwnerUsage(ctx context.Context, db openPlatformSQL, cmd *UsageBillingCommand, result *UsageBillingApplyResult) error {
	r := cmd.OwnerRoute
	if r == nil {
		return nil
	}
	if !r.OwnerBilling || r.OwnerID != cmd.UserID || r.AppID <= 0 || r.WalletID != 0 {
		return ErrUsageBillingRequestConflict
	}
	u := OpenPlatformUsage{WalletType: "owner", Model: cmd.Model, RequestID: cmd.RequestID, InputTokens: cmd.InputTokens, OutputTokens: cmd.OutputTokens, Points: "0.00000000", MediaType: cmd.MediaType, ImageCount: cmd.ImageCount}
	if result != nil && result.PointsCost != nil {
		u.Points = decimal.NewFromFloat(*result.PointsCost).StringFixed(8)
	}
	if r.ExternalUserID != "" {
		u.ExternalUserID = &r.ExternalUserID
	}
	meta := map[string]string{}
	if r.ExternalRequestID != "" {
		meta["external_request_id"] = r.ExternalRequestID
	}
	u.Metadata, _ = json.Marshal(meta)
	err := openPlatformOne(ctx, db, `INSERT INTO open_platform_usage(app_id,external_user_id,request_id,model,input_tokens,output_tokens,points,media_type,image_count,metadata)
 SELECT id,$3,$4,$5,$6,$7,$8,$9,$10,$11::jsonb FROM open_platform_applications WHERE id=$1 AND owner_id=$2 AND inference_key_id=$12 AND smart_routing RETURNING id,created_at`, []any{r.AppID, r.OwnerID, u.ExternalUserID, u.RequestID, u.Model, u.InputTokens, u.OutputTokens, u.Points, u.MediaType, u.ImageCount, string(u.Metadata), cmd.APIKeyID}, &u.ID, &u.CreatedAt)
	if err != nil {
		return err
	}
	return openPlatformAppendEvent(ctx, db, r.AppID, "usage.settled", u)
}
