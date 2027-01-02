// Copyright (c) 2026 WorkMesh. 保留所有权利。
package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/payment"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/shopspring/decimal"
)

const openPlatformOrderType = "app_points"
const openPlatformCheckoutPath = "/open-platform/checkout"

type OpenPlatformPackage struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	Price     string `json:"price"`
	Currency  string `json:"currency"`
	Points    string `json:"points"`
	SortOrder int    `json:"sort_order"`
	Enabled   bool   `json:"enabled"`
}

type OpenPlatformRechargeInput struct {
	ExpectedPrice  string `json:"expected_price,omitempty"`
	ExpectedPoints string `json:"expected_points,omitempty"`
	MerchantID     int64  `json:"merchant_id,omitempty"`
	AutoAllocate   bool   `json:"auto_allocate,omitempty"`
	Number         string `json:"merchant_order_no"`
	PackageID      int64  `json:"package_id"`
	Method         string `json:"payment_method"`
	ExternalUserID string `json:"external_user_id"`
}

type OpenPlatformRechargeOrder struct {
	MerchantID        int64      `json:"merchant_id,omitempty"`
	AllocationPending bool       `json:"allocation_pending,omitempty"`
	ID                int64      `json:"order_id"`
	AppID             int64      `json:"app_id"`
	PackageID         int64      `json:"package_id"`
	PackageName       string     `json:"package_name"`
	Number            string     `json:"merchant_order_no"`
	ExternalUserID    *string    `json:"external_user_id"`
	Price             string     `json:"price"`
	PayAmount         string     `json:"pay_amount"`
	Currency          string     `json:"currency"`
	Points            string     `json:"points"`
	Method            string     `json:"payment_method"`
	Status            string     `json:"status"`
	CreditedAt        *time.Time `json:"credited_at"`
	ExpiresAt         time.Time  `json:"expires_at"`
	CheckoutURL       string     `json:"checkout_url,omitempty"`
}

type openPlatformOrderSnapshot struct {
	appID                           int64
	input                           OpenPlatformRechargeInput
	pkg                             OpenPlatformPackage
	siteOrigin                      string
	authenticatedWithApplicationKey bool
}

const openPlatformPackageFields = "id,name,price::text,currency,points::text,sort_order,enabled"

func openPlatformPackageScan(p *OpenPlatformPackage) []any {
	return []any{&p.ID, &p.Name, &p.Price, &p.Currency, &p.Points, &p.SortOrder, &p.Enabled}
}

func (s *OpenPlatform) Packages(ctx context.Context, includeDisabled bool, offset int) ([]OpenPlatformPackage, error) {
	return openPlatformList(ctx, s.db, "SELECT "+openPlatformPackageFields+` FROM open_platform_recharge_packages
		WHERE $1 OR (enabled AND currency='CNY') ORDER BY sort_order,id LIMIT 100 OFFSET $2`, []any{includeDisabled, offset}, func(rows *sql.Rows, p *OpenPlatformPackage) error {
		return rows.Scan(openPlatformPackageScan(p)...)
	})
}

func (s *OpenPlatform) Package(ctx context.Context, id int64) (OpenPlatformPackage, error) {
	var p OpenPlatformPackage
	err := openPlatformOne(ctx, s.db, "SELECT "+openPlatformPackageFields+" FROM open_platform_recharge_packages WHERE id=$1", []any{id}, openPlatformPackageScan(&p)...)
	return p, err
}

func (s *OpenPlatform) SavePackage(ctx context.Context, id int64, p OpenPlatformPackage) (OpenPlatformPackage, error) {
	p.Name = strings.TrimSpace(p.Name)
	currency, currencyErr := payment.NormalizePaymentCurrency(p.Currency)
	points, pointsErr := openPlatformPositive(p.Points, 8)
	price, priceErr := openPlatformPositive(p.Price, 2)
	if p.Name == "" || utf8.RuneCountInString(p.Name) > 100 || currencyErr != nil || currency != payment.DefaultPaymentCurrency ||
		pointsErr != nil || priceErr != nil || price.Exponent() < -int32(payment.CurrencyMaxFractionDigits(currency)) ||
		price.GreaterThanOrEqual(decimal.New(1, 14)) || p.SortOrder < 0 || p.SortOrder > 1000000 {
		return p, errOpenPlatformInvalid
	}
	args := []any{p.Name, price.String(), currency, points.String(), p.SortOrder, p.Enabled}
	query := `INSERT INTO open_platform_recharge_packages(name,price,currency,points,sort_order,enabled)
		VALUES($1,$2::numeric,$3,$4::numeric,$5,$6)`
	if id > 0 {
		query = `UPDATE open_platform_recharge_packages SET name=$1,price=$2::numeric,currency=$3,points=$4::numeric,
			sort_order=$5,enabled=$6,updated_at=now() WHERE id=$7 AND currency='CNY'`
		args = append(args, id)
	}
	err := openPlatformOne(ctx, s.db, query+" RETURNING "+openPlatformPackageFields, args, openPlatformPackageScan(&p)...)
	return p, err
}

func (s *OpenPlatform) SavePackagePricing(ctx context.Context, id int64, priceInput, pointsInput string) (OpenPlatformPackage, error) {
	var p OpenPlatformPackage
	price, priceErr := openPlatformPositive(priceInput, 2)
	points, pointsErr := openPlatformPositive(pointsInput, 8)
	if priceErr != nil || pointsErr != nil || price.GreaterThanOrEqual(decimal.New(1, 14)) {
		return p, errOpenPlatformInvalid
	}
	whole, fraction, fractional := strings.Cut(points.String(), ".")
	for i := len(whole) - 3; i > 0; i -= 3 {
		whole = whole[:i] + "," + whole[i:]
	}
	if fractional {
		whole += "." + fraction
	}
	args := []any{whole + " 积分", price.String(), points.String()}
	query := "INSERT INTO open_platform_recharge_packages(name,price,currency,points) VALUES($1,$2::numeric,'CNY',$3::numeric)"
	if id > 0 {
		query = "UPDATE open_platform_recharge_packages SET name=$1,price=$2::numeric,points=$3::numeric,updated_at=now() WHERE id=$4 AND currency='CNY'"
		args = append(args, id)
	}
	err := openPlatformOne(ctx, s.db, query+" RETURNING "+openPlatformPackageFields, args, openPlatformPackageScan(&p)...)
	return p, err
}

func (s *OpenPlatform) SetPackageEnabled(ctx context.Context, id int64, enabled bool) (OpenPlatformPackage, error) {
	var p OpenPlatformPackage
	err := openPlatformOne(ctx, s.db, "UPDATE open_platform_recharge_packages SET enabled=$2,updated_at=now() WHERE id=$1 AND (NOT $2 OR currency='CNY') RETURNING "+openPlatformPackageFields,
		[]any{id, enabled}, openPlatformPackageScan(&p)...)
	return p, err
}

const openPlatformOrderFields = `o.id,s.app_id,s.package_id,s.package_name,s.merchant_order_no,s.external_user_id,
	o.amount::text,o.pay_amount::text,s.currency,s.points::text,o.payment_type,o.status,s.credited_at,o.expires_at,COALESCE(s.target_merchant_id,0),s.allocation_pending`

func openPlatformOrderScan(o *OpenPlatformRechargeOrder) []any {
	return []any{&o.ID, &o.AppID, &o.PackageID, &o.PackageName, &o.Number, &o.ExternalUserID,
		&o.Price, &o.PayAmount, &o.Currency, &o.Points, &o.Method, &o.Status, &o.CreditedAt, &o.ExpiresAt, &o.MerchantID, &o.AllocationPending}
}

func (s *OpenPlatform) RechargeOrder(ctx context.Context, appID, orderID int64, number string) (OpenPlatformRechargeOrder, error) {
	var order OpenPlatformRechargeOrder
	err := openPlatformOne(ctx, s.db, "SELECT "+openPlatformOrderFields+`
		FROM open_platform_recharge_orders s JOIN payment_orders o ON o.id=s.order_id
		WHERE ($1=0 OR s.app_id=$1) AND ($2=0 OR o.id=$2) AND ($3='' OR s.merchant_order_no=$3)
		AND ($2>0 OR ($1>0 AND $3<>''))`, []any{appID, orderID, number}, openPlatformOrderScan(&order)...)
	return order, err
}

func (s *OpenPlatform) RechargeOrders(ctx context.Context, appID, before, packageID int64, number, status string) ([]OpenPlatformRechargeOrder, error) {
	return openPlatformList(ctx, s.db, "SELECT "+openPlatformOrderFields+`
		FROM open_platform_recharge_orders s JOIN payment_orders o ON o.id=s.order_id
		WHERE ($1=0 OR s.app_id=$1) AND ($2=0 OR o.id<$2) AND ($3='' OR s.merchant_order_no=$3)
		  AND ($4='' OR o.status=$4) AND ($5=0 OR s.package_id=$5)
		ORDER BY o.id DESC LIMIT 100`, []any{appID, before, number, status, packageID}, func(rows *sql.Rows, o *OpenPlatformRechargeOrder) error {
		return rows.Scan(openPlatformOrderScan(o)...)
	})
}

type OpenPlatformPaymentMethod struct {
	Method   string `json:"payment_method"`
	Currency string `json:"currency"`
}

func (s *PaymentService) OpenPlatformPaymentMethods(ctx context.Context, packageID int64) ([]OpenPlatformPaymentMethod, error) {
	return s.platformPaymentMethods(ctx, packageID, 1, false)
}

func (s *PaymentService) PersonalPaymentMethods(ctx context.Context, packageID, quantity int64) ([]OpenPlatformPaymentMethod, error) {
	return s.platformPaymentMethods(ctx, packageID, quantity, true)
}

func (s *PaymentService) platformPaymentMethods(ctx context.Context, packageID, quantity int64, personal bool) ([]OpenPlatformPaymentMethod, error) {
	cfg, err := s.configService.GetPaymentConfig(ctx)
	if err != nil {
		return nil, err
	}
	methods := make([]OpenPlatformPaymentMethod, 0)
	if !cfg.Enabled || !s.paymentResume().isSigningConfigured() || len(s.configService.encryptionKey) != payment.AES256KeySize {
		return methods, nil
	}
	var amount float64
	if packageID > 0 {
		pkg, err := s.OpenPlatform().Package(ctx, packageID)
		if err != nil {
			return nil, err
		}
		if !pkg.Enabled || pkg.Currency != payment.DefaultPaymentCurrency {
			return nil, errOpenPlatformNotFound
		}
		price := pkg.Price
		if personal {
			price, _, err = personalTotals(pkg.Price, pkg.Points, quantity)
			if err != nil {
				return nil, err
			}
		}
		amount, err = strconv.ParseFloat(price, 64)
		if err != nil {
			return nil, err
		}
		if (cfg.MinAmount > 0 && amount < cfg.MinAmount) || (cfg.MaxAmount > 0 && amount > cfg.MaxAmount) {
			return methods, nil
		}
	}
	limits, err := s.configService.GetAvailableMethodLimits(ctx)
	if err != nil {
		return nil, err
	}
	for _, method := range cfg.EnabledTypes {
		info, ok := limits.Methods[method]
		if !ok || info.Currency != payment.DefaultPaymentCurrency {
			continue
		}
		if amount > 0 {
			if (info.SingleMin > 0 && amount < info.SingleMin) || (info.SingleMax > 0 && amount > info.SingleMax) {
				continue
			}
			selection, err := s.loadBalancer.SelectInstance(payment.WithStrictAmountSelection(ctx), "", method, payment.StrategyLeastAmount, amount)
			if err != nil || selection == nil || paymentProviderConfigCurrency(selection.ProviderKey, selection.Config) != info.Currency || (personal && (strings.EqualFold(selection.PaymentMode, "redirect") || (selection.ProviderKey != payment.TypeAlipay && selection.ProviderKey != payment.TypeWxpay))) {
				continue
			}
		}
		methods = append(methods, OpenPlatformPaymentMethod{Method: method, Currency: info.Currency})
	}
	return methods, nil
}

func (s *PaymentService) CreateOpenPlatformRecharge(ctx context.Context, app OpenPlatformApplication, input OpenPlatformRechargeInput, req CreateOrderRequest, authenticatedWithApplicationKey bool) (OpenPlatformRechargeOrder, error) {
	var order OpenPlatformRechargeOrder
	if !authenticatedWithApplicationKey {
		cfg, err := s.configService.GetPaymentConfig(ctx)
		if err != nil {
			return order, err
		}
		if cfg.APIOnly {
			return order, errPaymentAPIOnly
		}
	}
	if input.MerchantID < 0 || input.AutoAllocate != (input.MerchantID > 0) || (input.AutoAllocate && (app.Mode != "merchant" || input.ExternalUserID == "")) {
		return order, errOpenPlatformInvalid
	}
	if !openPlatformNumber.MatchString(input.Number) || input.PackageID <= 0 {
		return order, errOpenPlatformInvalid
	}
	if _, err := OpenPlatformExternalID(input.ExternalUserID, ""); err != nil {
		return order, err
	}
	input.Method = NormalizeVisibleMethod(input.Method)
	if input.Method == "" {
		return order, errOpenPlatformInvalid
	}
	platform := s.OpenPlatform()
	order, err := platform.RechargeOrder(ctx, app.ID, 0, input.Number)
	if err == nil {
		return s.replayOpenPlatformRecharge(ctx, order, input)
	}
	if err != errOpenPlatformNotFound {
		return order, err
	}
	// 智能应用没有总钱包时不能新建依赖总钱包入账的支付单。旧单仍可查询和重放。
	if app.Smart && !app.HasWallet {
		return order, errOpenPlatformInvalid
	}
	if input.AutoAllocate {
		account, e := platform.Account(ctx, app.ID, input.MerchantID)
		if e != nil {
			return order, e
		}
		if !account.Enabled || account.ExternalUserID != input.ExternalUserID {
			return order, errOpenPlatformConflict
		}
	}
	pkg, err := platform.Package(ctx, input.PackageID)
	if err != nil {
		return order, err
	}
	if !pkg.Enabled || pkg.Currency != payment.DefaultPaymentCurrency {
		return order, errOpenPlatformNotFound
	}
	if (input.ExpectedPrice != "" && input.ExpectedPrice != pkg.Price) || (input.ExpectedPoints != "" && input.ExpectedPoints != pkg.Points) {
		return order, errOpenPlatformConflict
	}
	if !s.paymentResume().isSigningConfigured() || len(s.configService.encryptionKey) != payment.AES256KeySize {
		return order, infraerrors.ServiceUnavailable("OPEN_PLATFORM_CHECKOUT_UNAVAILABLE", "收银台票据签名服务未配置")
	}
	amount, err := strconv.ParseFloat(pkg.Price, 64)
	if err != nil {
		return order, err
	}
	req.UserID, req.Amount, req.PaymentType, req.OrderType = app.OwnerID, amount, input.Method, openPlatformOrderType
	siteOrigin := req.SrcURL
	if siteOrigin == "" {
		siteOrigin = "https://" + req.SrcHost
	}
	siteURL, err := CanonicalizeReturnURL(siteOrigin+paymentResultReturnPath, req.SrcHost, "")
	if err != nil {
		return order, err
	}
	site, _ := url.Parse(siteURL)
	req.OpenPlatformOrder = &openPlatformOrderSnapshot{appID: app.ID, input: input, pkg: pkg, siteOrigin: site.Scheme + "://" + site.Host, authenticatedWithApplicationKey: authenticatedWithApplicationKey}
	result, err := s.CreateOrder(ctx, req)
	if err != nil {
		if err == errOpenPlatformConflict {
			order, err = platform.RechargeOrder(ctx, app.ID, 0, input.Number)
			if err == nil {
				return s.replayOpenPlatformRecharge(ctx, order, input)
			}
		}
		return order, err
	}
	order, err = platform.RechargeOrder(ctx, app.ID, result.OrderID, "")
	if err != nil {
		return order, err
	}
	return s.replayOpenPlatformRecharge(ctx, order, input)
}

func (s *PaymentService) replayOpenPlatformRecharge(ctx context.Context, order OpenPlatformRechargeOrder, input OpenPlatformRechargeInput) (OpenPlatformRechargeOrder, error) {
	external := ""
	if order.ExternalUserID != nil {
		external = *order.ExternalUserID
	}
	if order.MerchantID != input.MerchantID || order.PackageID != input.PackageID || order.Method != input.Method || external != input.ExternalUserID {
		return OpenPlatformRechargeOrder{}, errOpenPlatformConflict
	}
	claims := ResumeTokenClaims{OrderID: order.ID, CanonicalReturnURL: openPlatformCheckoutPath,
		ExpiresAt: order.ExpiresAt.Add(30 * time.Minute).Unix()}
	token, err := s.paymentResume().CreateToken(claims)
	if err != nil {
		return order, err
	}
	order.CheckoutURL = openPlatformCheckoutPath + "?ticket=" + url.QueryEscape(token)
	return order, nil
}

type OpenPlatformCheckout struct {
	OrderID     int64           `json:"order_id"`
	PackageName string          `json:"package_name"`
	PayAmount   string          `json:"pay_amount"`
	Currency    string          `json:"currency"`
	Points      string          `json:"points"`
	Status      string          `json:"status"`
	CreditedAt  *time.Time      `json:"credited_at"`
	ExpiresAt   time.Time       `json:"expires_at"`
	Payment     json.RawMessage `json:"payment,omitempty"`
	OAuthURL    string          `json:"oauth_url,omitempty"`
}

func (s *PaymentService) ResolveOpenPlatformCheckout(ctx context.Context, ticket string, verify, wechatBrowser bool, wechatResume string) (OpenPlatformCheckout, error) {
	var result OpenPlatformCheckout
	if ticket == "" || len(ticket) > 4096 {
		return result, errOpenPlatformInvalid
	}
	claims, err := s.paymentResume().ParseToken(ticket)
	if err != nil {
		return result, err
	}
	if claims.CanonicalReturnURL != openPlatformCheckoutPath || claims.UserID != 0 {
		return result, errOpenPlatformNotFound
	}
	order, err := s.OpenPlatform().RechargeOrder(ctx, 0, claims.OrderID, "")
	if err != nil {
		return result, err
	}
	if verify && order.CreditedAt == nil {
		order, err = s.VerifyOpenPlatformRecharge(ctx, order.AppID, order.ID)
		if err != nil {
			return result, err
		}
	}
	result = OpenPlatformCheckout{OrderID: order.ID, PackageName: order.PackageName, PayAmount: order.PayAmount, Currency: order.Currency,
		Points: order.Points, Status: order.Status, CreditedAt: order.CreditedAt, ExpiresAt: order.ExpiresAt}
	if order.Status == OrderStatusPending && time.Now().Before(order.ExpiresAt) {
		result.OAuthURL, err = s.prepareOpenPlatformCheckout(ctx, order.ID, ticket, wechatBrowser, wechatResume)
		if err != nil || result.OAuthURL != "" {
			return result, err
		}
		var encrypted *string
		err = openPlatformOne(ctx, s.entClient, "SELECT checkout FROM open_platform_recharge_orders WHERE order_id=$1", []any{order.ID}, &encrypted)
		if err == nil && encrypted != nil {
			var body string
			body, err = payment.Decrypt(*encrypted, s.configService.encryptionKey) //nolint:staticcheck // 收银台数据沿用已存储的加密格式。
			result.Payment = json.RawMessage(body)
		}
	}
	return result, err
}

func (s *PaymentService) persistOpenPlatformCheckout(ctx context.Context, result *CreateOrderResponse, sel *payment.InstanceSelection) error {
	body, err := json.Marshal(map[string]any{
		"pay_url": result.PayURL, "qr_code": result.QRCode, "client_secret": result.ClientSecret,
		"intent_id": result.IntentID, "currency": result.Currency, "country_code": result.CountryCode,
		"payment_env": result.PaymentEnv, "provider": sel.ProviderKey,
		"publishable_key": sel.Config[payment.ConfigKeyPublishableKey],
		"jsapi":           result.JSAPI,
	})
	if err != nil {
		return err
	}
	encrypted, err := payment.Encrypt(string(body), s.configService.encryptionKey) //nolint:staticcheck // 收银台凭据继续加密存储。
	if err != nil {
		return err
	}
	_, err = s.entClient.ExecContext(ctx, "UPDATE open_platform_recharge_orders SET checkout=$2,checkout_lease_expires_at=NULL WHERE order_id=$1", result.OrderID, encrypted)
	return err
}

func (s *PaymentService) VerifyOpenPlatformRecharge(ctx context.Context, appID, orderID int64) (OpenPlatformRechargeOrder, error) {
	platform := s.OpenPlatform()
	order, err := platform.RechargeOrder(ctx, appID, orderID, "")
	if err != nil {
		return order, err
	}
	if order.AllocationPending {
		if err = s.fulfillOpenPlatformRecharge(ctx, order.ID); err != nil {
			return order, err
		}
		return platform.RechargeOrder(ctx, appID, orderID, "")
	}
	paymentOrder, err := s.GetOrderByID(ctx, order.ID)
	if err != nil {
		return order, err
	}
	if _, err = s.VerifyOrderByOutTradeNo(ctx, paymentOrder.OutTradeNo, paymentOrder.UserID); err != nil {
		return order, err
	}
	return platform.RechargeOrder(ctx, appID, orderID, "")
}

func (s *PaymentService) fulfillOpenPlatformRecharge(ctx context.Context, id int64) error {
	return s.OpenPlatform().transact(ctx, func(db *dbent.Client) error {
		var appID int64
		var points string
		var credited *time.Time
		var target int64
		var pending bool
		var status string
		err := openPlatformOne(ctx, db, `SELECT s.app_id,s.points::text,s.credited_at,o.status,COALESCE(s.target_merchant_id,0),s.allocation_pending FROM open_platform_recharge_orders s
			JOIN payment_orders o ON o.id=s.order_id WHERE o.id=$1 FOR UPDATE OF o,s`,
			[]any{id}, &appID, &points, &credited, &status, &target, &pending)
		if err != nil || (credited != nil && !pending) {
			return err
		}
		if !pending && !slices.Contains([]string{OrderStatusPaid, OrderStatusRecharging, OrderStatusFailed}, status) {
			return errOpenPlatformConflict
		}
		amount, err := decimal.NewFromString(points)
		if err != nil {
			return err
		}
		var enabled bool
		if target != 0 {
			if err = openPlatformOne(ctx, db, `SELECT m.enabled AND a.status='active' AND a.mode='merchant' FROM open_platform_applications a JOIN open_platform_merchants m ON a.id=m.app_id WHERE a.id=$1 AND m.id=$2 FOR UPDATE OF a,m`, []any{appID, target}, &enabled); err != nil {
				return err
			}
			if pending && !enabled {
				return nil
			}
		}
		wallet, err := openPlatformWallet(ctx, db, appID, 0, true)
		if err != nil {
			return err
		}
		if pending {
			if _, err = db.ExecContext(ctx, "UPDATE open_platform_wallets SET reserved=reserved-$2::numeric WHERE id=$1", wallet.ID, points); err != nil {
				return err
			}
		} else if err = openPlatformLedgerChange(ctx, db, appID, wallet.ID, "recharge", strconv.FormatInt(id, 10), amount); err != nil {
			return err
		}
		if target > 0 {
			if enabled {
				if err = allocateRecharge(ctx, db, appID, target, id, wallet.ID, amount); err != nil {
					return err
				}
			} else if _, err = db.ExecContext(ctx, "UPDATE open_platform_wallets SET reserved=reserved+$2::numeric WHERE id=$1", wallet.ID, points); err != nil {
				return err
			}
		}
		if _, err = db.ExecContext(ctx, "UPDATE open_platform_recharge_orders SET credited_at=COALESCE(credited_at,now()),allocation_pending=$2 WHERE order_id=$1", id, target > 0 && !enabled); err != nil {
			return err
		}
		if !pending {
			if _, err = db.PaymentOrder.UpdateOneID(id).SetStatus(OrderStatusCompleted).SetCompletedAt(time.Now()).ClearFailedAt().ClearFailedReason().Save(ctx); err != nil {
				return err
			}
		}
		var order OpenPlatformRechargeOrder
		if err := openPlatformOne(ctx, db, "SELECT "+openPlatformOrderFields+
			" FROM open_platform_recharge_orders s JOIN payment_orders o ON o.id=s.order_id WHERE o.id=$1",
			[]any{id}, openPlatformOrderScan(&order)...); err != nil {
			return err
		}
		if pending {
			return openPlatformAppendEvent(ctx, db, appID, "recharge.allocated", order)
		}
		return openPlatformAppendEvent(ctx, db, appID, "recharge.credited", order)
	})
}

func (s *PaymentService) insertOpenPlatformRecharge(ctx context.Context, db *dbent.Client, order *dbent.PaymentOrder, snapshot *openPlatformOrderSnapshot) error {
	res, err := db.ExecContext(ctx, `INSERT INTO open_platform_recharge_orders
		(order_id,app_id,package_id,package_name,merchant_order_no,external_user_id,currency,points,site_origin,checkout_lease_expires_at,target_merchant_id)
		VALUES($1,$2,$3,$4,$5,NULLIF($6,''),$7,$8::numeric,$9,
		CASE WHEN $10 THEN NULL ELSE now()+interval '90 seconds' END,NULLIF($11::bigint,0)) ON CONFLICT (app_id,merchant_order_no) DO NOTHING`,
		order.ID, snapshot.appID, snapshot.pkg.ID, snapshot.pkg.Name, snapshot.input.Number, snapshot.input.ExternalUserID, snapshot.pkg.Currency, snapshot.pkg.Points, snapshot.siteOrigin, psStringValue(order.ProviderKey) == payment.TypeWxpay, snapshot.input.MerchantID)
	if err != nil {
		return err
	}
	count, err := res.RowsAffected()
	if err == nil && count == 0 {
		return errOpenPlatformConflict
	}
	return err
}

var errOpenPlatformCheckoutUnsupported = infraerrors.BadRequest("OPEN_PLATFORM_CHECKOUT_UNSUPPORTED", "该支付渠道不支持当前开放平台收银台")
