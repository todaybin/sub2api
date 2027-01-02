// 版权所有 (c) 2026 WorkMesh。保留所有权利。
package service

import (
	"context"
	"database/sql"
	"time"
)

// 账务只读视图仅返回实际扣分与店铺匹配所需的业务编号。
type AccountPointsEntry struct {
	ID         int64     `json:"id"`
	Points     string    `json:"points"`
	CreatedAt  time.Time `json:"created_at"`
	Reference  string    `json:"reference,omitempty"`
	Direction  string    `json:"direction,omitempty"`
	MerchantID int64     `json:"merchant_id,omitempty"`
}
type AccountPointsReport struct {
	Recharged string               `json:"recharged"`
	Owner     int64                `json:"owner_id"`
	Available string               `json:"available"`
	Spent     string               `json:"spent"`
	Usage     []AccountPointsEntry `json:"usage"`
	Transfers []AccountPointsEntry `json:"transfers"`
}

func (s *OpenPlatform) AccountPoints(ctx context.Context, owner, app, before, transferBefore int64) (r AccountPointsReport, err error) {
	r.Owner = owner
	err = openPlatformOne(ctx, s.db, `SELECT (points_balance-points_reserved)::text,
 (SELECT COALESCE(SUM(-amount),0)::text FROM points_ledger WHERE user_id=$1 AND kind='usage' AND amount<0)
, (SELECT COALESCE(SUM(points),0)::text FROM personal_points_orders WHERE owner_id=$1 AND credited_at IS NOT NULL AND refunded_at IS NULL)
 FROM users WHERE id=$1 AND status='active' AND deleted_at IS NULL`, []any{owner}, &r.Available, &r.Spent, &r.Recharged)
	if err != nil {
		return
	}
	r.Usage, err = openPlatformList(ctx, s.db, `SELECT l.id,(-l.amount)::text,l.created_at,
 CASE WHEN a.id IS NOT NULL THEN COALESCE(r.external_request_id,'') ELSE '' END
 FROM points_ledger l LEFT JOIN open_platform_applications a ON a.owner_id=l.user_id AND a.id=$2 AND a.inference_key_id=l.api_key_id
 LEFT JOIN points_reservations r ON r.id=l.operation_id AND r.user_id=l.user_id AND r.api_key_id=l.api_key_id
 WHERE l.user_id=$1 AND l.kind='usage' AND l.amount<0 AND ($3::bigint=0 OR l.id<$3)
 ORDER BY l.id DESC LIMIT 21`, []any{owner, app, before}, func(rows *sql.Rows, p *AccountPointsEntry) error {
		return rows.Scan(&p.ID, &p.Points, &p.CreatedAt, &p.Reference)
	})
	if err != nil {
		return
	}
	r.Transfers, err = openPlatformList(ctx, s.db, `SELECT t.id,t.amount::text,t.created_at,t.direction,t.merchant_id
 FROM (SELECT id,app_id,merchant_id,amount,direction,created_at,result FROM open_platform_transfers
 UNION ALL SELECT id,app_id,merchant_id,amount,'allocate',created_at,'{}'::jsonb FROM open_platform_owner_allocations WHERE status='allocated') t JOIN open_platform_applications a ON a.id=t.app_id AND a.owner_id=$1
 WHERE t.app_id=$2 AND t.result IS NOT NULL AND ($3::bigint=0 OR t.id<$3)
 ORDER BY t.id DESC LIMIT 21`, []any{owner, app, transferBefore}, func(rows *sql.Rows, p *AccountPointsEntry) error {
		return rows.Scan(&p.ID, &p.Points, &p.CreatedAt, &p.Direction, &p.MerchantID)
	})
	return
}
