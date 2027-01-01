// 版权所有 (c) 2027 成都众联思索科技有限公司，保留所有权利。
package service

import (
	"context"
	"fmt"
	dbent "github.com/Wei-Shaw/sub2api/ent"
	"strings"
)

// OwnerAllocationKey 仅在店主明确同意后签发，不能推理、收回或管理应用。
func (s *OpenPlatform) OwnerAllocationKey(ctx context.Context, owner, app, version int64, store string) (string, error) {
	if store == "" || len(store) > 90 || strings.ContainsAny(store, " \t\r\n") {
		return "", errOpenPlatformInvalid
	}
	var id int64
	err := s.transact(ctx, func(db *dbent.Client) error {
		var locked int64
		if err := openPlatformOne(ctx, db, `SELECT id FROM open_platform_applications WHERE id=$1 AND owner_id=$2 AND version=$3 AND smart_routing AND status='active' AND 'points:transfer'=ANY(string_to_array(permissions,',')) AND EXISTS(SELECT 1 FROM open_platform_keys WHERE app_id=$1 AND runtime_store=$4 AND revoked_at IS NULL) FOR UPDATE`, []any{app, owner, version, store}, &locked); err != nil {
			return err
		}
		slot := "fund:" + store
		e := openPlatformOne(ctx, db, "SELECT id FROM open_platform_keys WHERE app_id=$1 AND runtime_store=$2 AND scopes='owner:allocate' AND revoked_at IS NULL", []any{app, slot}, &id)
		if e != errOpenPlatformNotFound {
			return e
		}
		k, e := issueApplicationKey(ctx, db, app, "店铺个人积分划拨 "+store, []string{"points:transfer"})
		if e != nil {
			return e
		}
		id = k.ID
		_, e = db.ExecContext(ctx, "UPDATE open_platform_keys SET runtime_store=$1, scopes='owner:allocate' WHERE id=$2", slot, id)
		return e
	})
	if err != nil {
		return "", err
	}
	return s.RevealApplicationKey(ctx, owner, app, id)
}

type OwnerAllocation struct {
	ID       int64  `json:"id"`
	Merchant int64  `json:"merchant_id"`
	Number   string `json:"merchant_transfer_no"`
	Points   string `json:"points"`
	Status   string `json:"status"`
}

// OwnerAllocate 取消时写入同号终态，防止退款与延迟划拨同时成功。
func (s *OpenPlatform) OwnerAllocate(ctx context.Context, app int64, number, op, value string, merchant int64) (OwnerAllocation, error) {
	out := OwnerAllocation{Number: number}
	if !openPlatformNumber.MatchString(number) {
		return out, errOpenPlatformInvalid
	}
	err := s.transact(ctx, func(db *dbent.Client) error {
		var owner int64
		if err := openPlatformOne(ctx, db, "SELECT owner_id FROM open_platform_applications WHERE id=$1 AND smart_routing AND status='active' FOR UPDATE", []any{app}, &owner); err != nil {
			return err
		}
		e := openPlatformOne(ctx, db, "SELECT id,merchant_id,amount::text,status FROM open_platform_owner_allocations WHERE app_id=$1 AND transfer_no=$2", []any{app, number}, &out.ID, &out.Merchant, &out.Points, &out.Status)
		if op == "query" {
			return e
		}
		n, err := openPlatformPositive(value, 8)
		if err != nil || merchant <= 0 || (op != "allocate" && op != "cancel") {
			return errOpenPlatformInvalid
		}
		if e == nil {
			if out.Merchant != merchant || out.Points != n.StringFixed(8) {
				return errOpenPlatformConflict
			}
			return nil
		}
		if e != errOpenPlatformNotFound {
			return e
		}
		var enabled bool
		if e = openPlatformOne(ctx, db, "SELECT enabled FROM open_platform_merchants WHERE app_id=$1 AND id=$2 AND account_type='external' FOR UPDATE", []any{app, merchant}, &enabled); e != nil {
			return e
		}
		out.Status = "cancelled"
		out.Merchant = merchant
		out.Points = n.StringFixed(8)
		if op == "allocate" {
			if !enabled {
				return errOpenPlatformConflict
			}
			out.Status = "allocated"
		}
		if e = openPlatformOne(ctx, db, "INSERT INTO open_platform_owner_allocations(app_id,owner_id,merchant_id,transfer_no,amount,status) VALUES($1,$2,$3,$4,$5,$6) RETURNING id", []any{app, owner, merchant, number, out.Points, out.Status}, &out.ID); e != nil || op == "cancel" {
			return e
		}
		var balance string
		e = openPlatformOne(ctx, db, `UPDATE users SET points_balance=points_balance-$2::numeric,updated_at=now() WHERE id=$1 AND status='active' AND deleted_at IS NULL AND points_balance-points_reserved>=$2::numeric RETURNING points_balance::text`, []any{owner, out.Points}, &balance)
		if e == errOpenPlatformNotFound {
			return errOpenPlatformFunds
		}
		if e != nil {
			return e
		}
		ref := fmt.Sprintf("owner-allocation:%d", out.ID)
		if _, e = db.ExecContext(ctx, "INSERT INTO points_ledger(user_id,operation_id,kind,amount,balance_after,notes) VALUES($1,$2,'allocate',-$3::numeric,$4::numeric,$5)", owner, ref, out.Points, balance, fmt.Sprintf("应用 #%d 会员 #%d", app, merchant)); e != nil {
			return e
		}
		wallet, e := openPlatformWallet(ctx, db, app, merchant, true)
		if e != nil {
			return e
		}
		return openPlatformLedgerChange(ctx, db, app, wallet.ID, "allocate", ref, n)
	})
	return out, err
}
func (s *OpenPlatform) OwnerCanAllocate(ctx context.Context, app int64, value string) (bool, error) {
	n, e := openPlatformPositive(value, 8)
	if e != nil {
		return false, e
	}
	var ok bool
	e = openPlatformOne(ctx, s.db, "SELECT u.points_balance-u.points_reserved>=$2::numeric FROM users u JOIN open_platform_applications a ON a.owner_id=u.id WHERE a.id=$1 AND a.smart_routing AND u.status='active'", []any{app, n.String()}, &ok)
	return ok, e
}
