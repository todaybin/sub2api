// Copyright (c) 2026 WorkMesh. 保留所有权利。
package service

import (
	"context"
	"encoding/json"
	"log/slog"
	"strconv"
	"time"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/ent/paymentorder"
	"github.com/Wei-Shaw/sub2api/internal/payment"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/shopspring/decimal"
)

func (s *PaymentService) RefundOpenPlatformRecharge(ctx context.Context, orderID int64, reason string) (*RefundResult, error) {
	if _, err := s.OpenPlatform().RechargeOrder(ctx, 0, orderID, ""); err != nil {
		return nil, err
	}
	plan, result, err := s.PrepareRefund(ctx, orderID, 0, reason, false, true)
	if err != nil || result != nil {
		return result, err
	}
	return s.ExecuteRefund(ctx, plan)
}

func (s *PaymentService) executeOpenPlatformRefund(ctx context.Context, p *RefundPlan) (*RefundResult, error) {
	if p.Order.PaymentTradeNo == "" {
		return nil, infraerrors.BadRequest("PAYMENT_TRADE_REQUIRED", "退款前需要确认支付渠道交易号")
	}
	err := s.OpenPlatform().transact(ctx, func(db *dbent.Client) error {
		count, err := db.PaymentOrder.Update().Where(paymentorder.IDEQ(p.OrderID),
			paymentorder.StatusIn(OrderStatusCompleted, OrderStatusRefundFailed)).
			SetStatus(OrderStatusRefundPending).SetRefundAmount(p.RefundAmount).SetRefundReason(p.Reason).Save(ctx)
		if err != nil {
			return err
		}
		if count != 1 {
			return errOpenPlatformConflict
		}
		if p.Order.OrderType == personalOrderType {
			return holdPersonalRefund(ctx, db, p)
		}
		var appID int64
		var points string
		if err := openPlatformOne(ctx, db, `UPDATE open_platform_recharge_orders SET refund_held=true,refund_query_due_at=now()+interval '2 minutes'
			WHERE order_id=$1 AND credited_at IS NOT NULL AND NOT allocation_pending AND NOT refund_held RETURNING app_id,points::text`,
			[]any{p.OrderID}, &appID, &points); err != nil {
			return err
		}
		var walletID int64
		err = openPlatformOne(ctx, db, `UPDATE open_platform_wallets SET reserved=reserved+$2::numeric
			WHERE app_id=$1 AND merchant_id IS NOT DISTINCT FROM (SELECT target_merchant_id FROM open_platform_recharge_orders WHERE order_id=$3) AND balance-reserved >= $2::numeric RETURNING id`, []any{appID, points, p.OrderID}, &walletID)
		if err == errOpenPlatformNotFound {
			return errOpenPlatformFunds
		}
		if err != nil {
			return err
		}
		return saveOpenPlatformRefundPending(ctx, db, p.OrderID, map[string]any{"refundAmount": p.RefundAmount, "reason": p.Reason, "deductionHeld": true, "deductionType": payment.DeductionTypeNone})
	})
	if err != nil {
		return nil, err
	}

	// 请求结果不明时保留冻结，后续查单收敛到渠道返回的状态。
	resp, err := s.gwRefund(ctx, p)
	if err != nil {
		s.writeAuditLog(ctx, p.OrderID, "REFUND_QUERY_REQUIRED", "admin", map[string]any{"error": psErrMsg(err)})
		return &RefundResult{Success: false, Warning: "退款结果等待渠道确认"}, nil
	}
	switch resp.Status {
	case payment.ProviderStatusSuccess, payment.ProviderStatusRefunded:
		return s.finalizePendingRefundSuccess(ctx, p)
	case payment.ProviderStatusPending:
		return s.markOpenPlatformRefundPending(ctx, p, resp)
	default:
		return &RefundResult{Success: false, Warning: "退款结果等待渠道确认"}, nil
	}
}

func saveOpenPlatformRefundPending(ctx context.Context, db *dbent.Client, orderID int64, detail map[string]any) error {
	raw, err := json.Marshal(detail)
	if err != nil {
		return err
	}
	_, err = db.ExecContext(ctx, `INSERT INTO payment_audit_logs(order_id,action,detail,operator,created_at)
 VALUES($1,'REFUND_PENDING',$2,'admin',now())
 ON CONFLICT(order_id,action) DO UPDATE SET detail=excluded.detail,created_at=excluded.created_at`, strconv.FormatInt(orderID, 10), string(raw))
	return err
}

// 首次冻结与待确认审计在同一事务提交，渠道调用中断后仍可按原交易号查询。
func (s *PaymentService) markOpenPlatformRefundPending(ctx context.Context, p *RefundPlan, resp *payment.RefundResponse) (*RefundResult, error) {
	err := s.OpenPlatform().transact(ctx, func(db *dbent.Client) error {
		count, err := db.PaymentOrder.Update().Where(paymentorder.IDEQ(p.OrderID), paymentorder.StatusEQ(OrderStatusRefundPending)).SetUpdatedAt(time.Now()).Save(ctx)
		if err != nil {
			return err
		}
		if count != 1 {
			return errOpenPlatformConflict
		}
		return saveOpenPlatformRefundPending(ctx, db, p.OrderID, map[string]any{"refundID": refundResponseID(resp), "refundAmount": p.RefundAmount, "reason": p.Reason, "deductionHeld": true, "deductionType": payment.DeductionTypeNone})
	})
	return &RefundResult{Success: false, Warning: "退款结果等待渠道确认"}, err
}

// 持久化下次查询时间，多个实例及重启恢复均只认领到期订单。
func (s *PaymentService) reconcileOpenPlatformRefunds(ctx context.Context) error {
	for _, table := range []string{"personal_points_orders", "open_platform_recharge_orders"} {
		for i := 0; i < 10; i++ {
			var id int64
			err := openPlatformOne(ctx, s.entClient, `WITH due AS (
   SELECT r.order_id FROM `+table+` r JOIN payment_orders o ON o.id=r.order_id
   WHERE r.refund_held AND o.status='REFUND_PENDING' AND r.refund_query_due_at<=now()
   ORDER BY r.refund_query_due_at LIMIT 1 FOR UPDATE OF r SKIP LOCKED
  ) UPDATE `+table+` r SET refund_query_due_at=now()+interval '5 minutes'
  FROM due WHERE r.order_id=due.order_id RETURNING r.order_id`, nil, &id)
			if err == errOpenPlatformNotFound {
				break
			}
			if err != nil {
				return err
			}
			if _, err = s.QueryAndFinalizeRefund(ctx, id); err != nil {
				slog.Warn("查询开放平台退款失败", "order_id", id, "error", err)
			}
		}
	}
	return nil
}

func finishOpenPlatformRefund(ctx context.Context, db *dbent.Client, orderID int64, success bool) error {
	var appID int64
	var points string
	err := openPlatformOne(ctx, db, `UPDATE open_platform_recharge_orders SET refund_held=false,refund_query_due_at=NULL
		WHERE order_id=$1 AND refund_held RETURNING app_id,points::text`, []any{orderID}, &appID, &points)
	if err != nil {
		return err
	}
	var walletID int64
	err = openPlatformOne(ctx, db, `UPDATE open_platform_wallets SET reserved=reserved-$2::numeric
		WHERE app_id=$1 AND merchant_id IS NOT DISTINCT FROM (SELECT target_merchant_id FROM open_platform_recharge_orders WHERE order_id=$3) AND reserved >= $2::numeric RETURNING id`, []any{appID, points, orderID}, &walletID)
	if err != nil || !success {
		return err
	}
	amount, err := decimal.NewFromString(points)
	if err != nil {
		return err
	}
	if err = openPlatformLedgerChange(ctx, db, appID, walletID, "refund", strconv.FormatInt(orderID, 10), amount.Neg()); err != nil {
		return err
	}
	var order OpenPlatformRechargeOrder
	if err := openPlatformOne(ctx, db, "SELECT "+openPlatformOrderFields+
		" FROM open_platform_recharge_orders s JOIN payment_orders o ON o.id=s.order_id WHERE o.id=$1",
		[]any{orderID}, openPlatformOrderScan(&order)...); err != nil {
		return err
	}
	return openPlatformAppendEvent(ctx, db, appID, "recharge.refunded", order)
}
