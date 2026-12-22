// Copyright (c) 2026 WorkMesh. 保留所有权利。
package service

import (
	"context"
	"database/sql"
	"fmt"
	"math"
	"strings"

	"github.com/shopspring/decimal"
)

// 批量任务采用持久化冻结，后台处理及重启恢复均使用创建时的钱包和兑换率。
func OpenPlatformBatchHold(ctx context.Context, tx *sql.Tx, cmd *BatchImageBalanceHoldCommand, action string) (*BatchImageBalanceHoldResult, error) {
	scope := cmd.OpenPlatform
	if scope == nil || scope.OwnerID != cmd.UserID || math.IsNaN(cmd.HoldAmount) || math.IsInf(cmd.HoldAmount, 0) || cmd.HoldAmount < 0 || math.IsNaN(cmd.ActualAmount) || math.IsInf(cmd.ActualAmount, 0) || cmd.ActualAmount < 0 {
		return nil, ErrUsageBillingRequestConflict
	}
	if action != "reserve" && action != "capture" && action != "release" {
		return nil, ErrUsageBillingRequestConflict
	}
	if action == "reserve" {
		var rate float64
		err := openPlatformOne(ctx, tx, `SELECT g.points_per_usd FROM api_keys k JOIN groups g ON g.id=k.group_id
  JOIN open_platform_applications a ON a.inference_key_id=k.id
  WHERE k.id=$1 AND k.user_id=$2 AND a.id=$3 AND a.status='active' AND g.allow_points_billing AND g.status='active'
  FOR SHARE OF g`, []any{cmd.APIKeyID, cmd.UserID, scope.AppID}, &rate)
		if err != nil {
			return nil, err
		}
		if err = ValidateGroupPointsRate(true, rate); err != nil {
			return nil, err
		}
		amount := decimal.NewFromFloat(PointsCost(cmd.HoldAmount, rate))
		var id int64
		err = openPlatformOne(ctx, tx, `UPDATE open_platform_wallets SET reserved=reserved+$3::numeric
   WHERE app_id=$1 AND id=$2 AND balance-reserved>=$3::numeric RETURNING id`, []any{scope.AppID, scope.WalletID, amount.String()}, &id)
		if err == errOpenPlatformNotFound {
			return nil, ErrBatchImageInsufficientBalance
		}
		if err != nil {
			return nil, err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO open_platform_batch_holds(batch_id,app_id,wallet_id,amount,points_per_unit,state)
  VALUES($1,$2,$3,$4::numeric,$5,'reserved')`, cmd.BatchID, scope.AppID, scope.WalletID, amount.String(), rate)
		return &BatchImageBalanceHoldResult{}, err
	}
	var state string
	var amount, rate float64
	err := openPlatformOne(ctx, tx, `SELECT state,amount,points_per_unit FROM open_platform_batch_holds WHERE batch_id=$1 AND app_id=$2 AND wallet_id=$3 FOR UPDATE`, []any{cmd.BatchID, scope.AppID, scope.WalletID}, &state, &amount, &rate)
	if err == errOpenPlatformNotFound && action == "release" {
		return &BatchImageBalanceHoldResult{}, nil
	}
	if err != nil {
		return nil, err
	}
	if state != "reserved" {
		if action == "capture" && state != "captured" {
			return nil, ErrUsageBillingRequestConflict
		}
		return &BatchImageBalanceHoldResult{}, nil
	}
	next := "released"
	if action == "capture" {
		if PointsCost(cmd.ActualAmount, rate)-amount > 0.00000001 {
			return nil, ErrBatchImageSettlementCostExceedsHold
		}
		bill := &UsageBillingCommand{RequestID: cmd.RequestID, APIKeyID: cmd.APIKeyID, UserID: cmd.UserID, Model: cmd.Model, MediaType: "image", ImageCount: cmd.ImageCount, PointsReservationID: BatchImageHoldRequestID(cmd.BatchID)}
		if err := OpenPlatformSettleUsage(ctx, tx, bill, scope.AppID, scope.WalletID, scope.ExternalUserID, amount, PointsCost(cmd.ActualAmount, rate)); err != nil {
			return nil, err
		}
		next = "captured"
	} else {
		var id int64
		err = openPlatformOne(ctx, tx, `UPDATE open_platform_wallets SET reserved=reserved-$3 WHERE app_id=$1 AND id=$2 AND reserved>=$3 RETURNING id`, []any{scope.AppID, scope.WalletID, amount}, &id)
		if err != nil {
			return nil, err
		}
	}
	_, err = tx.ExecContext(ctx, "UPDATE open_platform_batch_holds SET state=$2 WHERE batch_id=$1", cmd.BatchID, next)
	return &BatchImageBalanceHoldResult{}, err
}

// 为任务查询保留调用标识的精确匹配语义。
func OpenPlatformBatchOwnerFilter(ctx context.Context, args *[]any) string {
	scope, ok := OpenPlatformBillingFromContext(ctx)
	if !ok {
		return " AND open_platform_scope IS NULL"
	}
	first := len(*args) + 1
	*args = append(*args, scope.AppID, scope.WalletID, scope.ExternalUserID)
	query := " AND (open_platform_scope->>'app_id')::bigint=$APP AND (open_platform_scope->>'wallet_id')::bigint=$WALLET AND open_platform_scope->>'external_user_id'=$EXTERNAL"
	return strings.NewReplacer("$APP", "$"+fmt.Sprint(first), "$WALLET", "$"+fmt.Sprint(first+1), "$EXTERNAL", "$"+fmt.Sprint(first+2)).Replace(query)
}
