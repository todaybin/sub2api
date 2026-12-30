package service

import (
	"context"
	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/shopspring/decimal"
	"strconv"
)

// 调用方锁定订单、应用、子账号和总钱包，所有流水在同一事务提交。
func allocateRecharge(ctx context.Context, db *dbent.Client, appID, target, order, total int64, amount decimal.Decimal) error {
	child, e := openPlatformWallet(ctx, db, appID, target, true)
	if e != nil {
		return e
	}
	var transfer int64
	// 保留内部单号空间，外部划拨接口不接受斜杠。
	e = openPlatformOne(ctx, db, `INSERT INTO open_platform_transfers(app_id,merchant_id,merchant_transfer_no,direction,amount,result)
 VALUES($1,$2,$3,'allocate',$4::numeric,jsonb_build_object('order_id',$5::bigint)) RETURNING id`, []any{appID, target, "recharge/" + strconv.FormatInt(order, 10), amount.String(), order}, &transfer)
	if e != nil {
		return e
	}
	ref := strconv.FormatInt(transfer, 10)
	if e = openPlatformLedgerChange(ctx, db, appID, total, "allocate", ref, amount.Neg()); e != nil {
		return e
	}
	return openPlatformLedgerChange(ctx, db, appID, child.ID, "allocate", ref, amount)
}
