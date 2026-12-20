// Copyright (c) 2026 WorkMesh. 保留所有权利。
package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/payment"
	"github.com/Wei-Shaw/sub2api/internal/payment/provider"
)

// 仅收银台持有订单票据时启动微信授权，并将授权结果绑定到原订单。
func (s *PaymentService) prepareOpenPlatformCheckout(ctx context.Context, id int64, ticket string, wechatBrowser bool, resume string) (string, error) {
	order, err := s.GetOrderByID(ctx, id)
	if err != nil {
		return "", err
	}
	if order.OrderType != openPlatformOrderType {
		return "", errOpenPlatformNotFound
	}
	var saved, mode *string
	if err = openPlatformOne(ctx, s.entClient, "SELECT checkout,checkout_mode FROM open_platform_recharge_orders WHERE order_id=$1", []any{id}, &saved, &mode); err != nil {
		return "", err
	}
	if saved != nil {
		return "", nil
	}
	deferred, _ := order.ProviderSnapshot["open_platform_checkout_deferred"].(bool)
	openID := ""
	if deferred && wechatBrowser && (mode == nil || *mode == "jsapi") {
		if resume == "" {
			if _, _, err := s.getWeChatPaymentOAuthCredential(ctx); err != nil {
				return "", err
			}
			values := url.Values{"payment_type": {payment.TypeWxpay}, "scope": {"snsapi_base"}, "order_type": {openPlatformOrderType},
				"checkout_ticket": {ticket}, "redirect": {openPlatformCheckoutPath + "?ticket=" + url.QueryEscape(ticket)}}
			return "/api/v1/auth/oauth/wechat/payment/start?" + values.Encode(), nil
		}
		claims, err := s.paymentResume().ParseWeChatPaymentResumeToken(resume)
		if err != nil {
			return "", err
		}
		if claims.CheckoutOrderID != id || claims.PaymentType != payment.TypeWxpay || claims.OrderType != openPlatformOrderType {
			return "", errOpenPlatformInvalid
		}
		openID = claims.OpenID
	} else if resume != "" || (mode != nil && *mode == "jsapi") {
		return "", errOpenPlatformCheckoutUnsupported
	}
	return "", s.recoverOpenPlatformCheckout(ctx, order, openID)
}

// 复用原交易号恢复下单，租约阻止重复点击或多实例并发创建支付。
func (s *PaymentService) recoverOpenPlatformCheckout(ctx context.Context, order *dbent.PaymentOrder, openID string) error {
	id := order.ID
	var claimed int64
	err := openPlatformOne(ctx, s.entClient, `UPDATE open_platform_recharge_orders s
 SET checkout_lease_expires_at=now()+interval '90 seconds',checkout_mode=COALESCE(s.checkout_mode,$2),checkout_payer_hash=COALESCE(s.checkout_payer_hash,$3)
 FROM payment_orders o WHERE s.order_id=$1 AND o.id=s.order_id AND o.status='PENDING'
 AND o.expires_at>now() AND s.checkout IS NULL AND (s.checkout_mode IS NULL OR s.checkout_mode=$2)
 AND (s.checkout_payer_hash IS NULL OR s.checkout_payer_hash=$3)
 AND (s.checkout_lease_expires_at IS NULL OR s.checkout_lease_expires_at<now())
 RETURNING s.order_id`, []any{id, openPlatformCheckoutMode(openID), openPlatformPayerHash(openID)}, &claimed)
	if err == errOpenPlatformNotFound {
		return nil
	}
	if err != nil {
		return err
	}
	// 保留失败租约，网关超时后仍按原交易号重试。
	inst, err := s.getOrderProviderInstance(ctx, order)
	if err != nil {
		return err
	}
	if inst == nil {
		return fmt.Errorf("恢复开放平台收银台 %d 缺少原支付渠道", id)
	}
	config, err := s.configService.decryptConfig(inst.Config)
	if err != nil {
		return err
	}
	prov, err := provider.CreateProvider(inst.ProviderKey, strconv.FormatInt(inst.ID, 10), config)
	if err != nil {
		return err
	}
	if err := validateProviderSnapshotMetadata(order, inst.ProviderKey, providerMerchantIdentityMetadata(prov)); err != nil {
		return err
	}
	cfg, err := s.configService.GetPaymentConfig(ctx)
	if err != nil {
		return err
	}
	sel := &payment.InstanceSelection{InstanceID: strconv.FormatInt(inst.ID, 10), ProviderKey: inst.ProviderKey, Config: config, SupportedTypes: inst.SupportedTypes, PaymentMode: inst.PaymentMode}
	if snapshot := psOrderProviderSnapshot(order); snapshot != nil {
		sel.PaymentMode = snapshot.PaymentMode
	}
	req := CreateOrderRequest{UserID: order.UserID, PaymentType: order.PaymentType, OrderType: openPlatformOrderType, Amount: order.Amount, OpenID: openID}
	if openID != "" {
		if err := s.validateSelectedCreateOrderInstance(ctx, req, sel); err != nil {
			return err
		}
		// JSAPI 回调按公众号 AppID 验证，快照必须先于渠道请求落盘。
		next := buildPaymentOrderProviderSnapshot(sel, req)
		next["open_platform_checkout_deferred"] = true
		if snapshot := psOrderProviderSnapshot(order); snapshot == nil || !strings.EqualFold(snapshot.MerchantID, sel.Config["mchId"]) {
			return errOpenPlatformConflict
		}
		if _, err := s.entClient.PaymentOrder.UpdateOneID(order.ID).SetProviderSnapshot(next).Save(ctx); err != nil {
			return err
		}
	}
	result, err := s.invokeProvider(ctx, order, req, cfg, order.Amount, payment.FormatAmountForCurrency(order.PayAmount, PaymentOrderCurrency(order)), order.PayAmount, nil, sel)
	if err != nil {
		return err
	}
	return s.persistOpenPlatformCheckout(ctx, result, sel)
}

func openPlatformPayerHash(openID string) any {
	if openID == "" {
		return nil
	}
	hash := sha256.Sum256([]byte(openID))
	return hex.EncodeToString(hash[:])
}

func openPlatformCheckoutMode(openID string) string {
	if openID != "" {
		return "jsapi"
	}
	return "native"
}

func (s *PaymentService) openPlatformProviderReturnURL(ctx context.Context, order *dbent.PaymentOrder) (string, error) {
	var origin string
	if err := openPlatformOne(ctx, s.entClient, "SELECT site_origin FROM open_platform_recharge_orders WHERE order_id=$1", []any{order.ID}, &origin); err != nil {
		return "", err
	}
	token, err := s.paymentResume().CreateToken(ResumeTokenClaims{OrderID: order.ID, CanonicalReturnURL: openPlatformCheckoutPath, ExpiresAt: order.ExpiresAt.Add(30 * time.Minute).Unix()})
	if err != nil {
		return "", err
	}
	return origin + openPlatformCheckoutPath + "?ticket=" + url.QueryEscape(token), nil
}
