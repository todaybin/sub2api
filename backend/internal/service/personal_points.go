// 版权所有 (c) 2027 WorkMesh。保留所有权利。
package service

import (
	"context"
	"database/sql"
	"errors"
	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/payment"
	"github.com/shopspring/decimal"
	"time"
)

const personalOrderType = "personal_points"

func pointsOrderType(t string) bool { return t == openPlatformOrderType || t == personalOrderType }

type personalSnapshot struct {
	pkg         OpenPlatformPackage
	number      string
	quantity    int64
	totalPoints string
}
type PersonalCheckout struct {
	Quantity  *int64 `json:"quantity,omitempty"`
	PackageID int64  `json:"package_id"`
	Number    string `json:"request_no"`
	Price     string `json:"expected_price"`
	Points    string `json:"expected_points"`
	Method    string `json:"payment_method"`
}
type PersonalOrder struct {
	Quantity  int64     `json:"quantity"`
	ID        int64     `json:"id"`
	Number    string    `json:"order_no"`
	PackageID int64     `json:"package_id"`
	Package   string    `json:"package_name"`
	Price     string    `json:"price"`
	Points    string    `json:"points"`
	Method    string    `json:"payment_method"`
	Status    string    `json:"status"`
	Source    string    `json:"source"`
	Created   time.Time `json:"created_at"`
	Expires   time.Time `json:"expires_at"`
	QR        string    `json:"qr_code,omitempty"`
}

const personalFields = `SELECT r.quantity,o.id,o.out_trade_no,r.package_id,r.package_name,o.pay_amount::numeric(20,2)::text,r.points::text,o.payment_type,o.status,'AI 助手',o.created_at,o.expires_at,
 CASE WHEN o.id=$2::bigint AND o.status='PENDING' AND o.expires_at>now() THEN COALESCE(o.qr_code,'') ELSE '' END
 FROM personal_points_orders r JOIN payment_orders o ON o.id=r.order_id AND o.user_id=r.owner_id
 WHERE r.owner_id=$1 AND o.order_type='personal_points'`

func (p *PersonalOrder) scan() []any {
	return []any{&p.Quantity, &p.ID, &p.Number, &p.PackageID, &p.Package, &p.Price, &p.Points, &p.Method, &p.Status, &p.Source, &p.Created, &p.Expires, &p.QR}
}
func (s *OpenPlatform) PersonalHistory(ctx context.Context, owner, before int64) ([]PersonalOrder, error) {
	return openPlatformList(ctx, s.db, personalFields+` AND ($2=0 OR o.id<$2) ORDER BY o.id DESC LIMIT 21`, []any{owner, before}, func(rows *sql.Rows, p *PersonalOrder) error { return rows.Scan(p.scan()...) })
}
func (s *PaymentService) PersonalStatus(ctx context.Context, owner, id int64, verify bool) (p PersonalOrder, err error) {
	if id <= 0 {
		return p, errOpenPlatformInvalid
	}
	err = openPlatformOne(ctx, s.entClient, personalFields+" AND o.id=$2", []any{owner, id}, p.scan()...)
	if err == nil && verify && (p.Status == OrderStatusPending || p.Status == OrderStatusExpired) {
		if _, err = s.VerifyOrderByOutTradeNo(ctx, p.Number, owner); err == nil {
			return s.PersonalStatus(ctx, owner, id, false)
		}
	}
	return
}

// 按套餐单价计算整单，保留到分和八位积分。支付服务最终接收的金额必须能精确还原到分。
func personalTotals(price, points string, quantity int64) (string, string, error) {
	if quantity < 1 || quantity > 99 {
		return "", "", errOpenPlatformInvalid
	}
	unit, err := openPlatformPositive(price, 2)
	if err != nil {
		return "", "", err
	}
	credit, err := openPlatformPositive(points, 8)
	if err != nil {
		return "", "", err
	}
	count := decimal.NewFromInt(quantity)
	total, grant := unit.Mul(count), credit.Mul(count)
	if grant.GreaterThanOrEqual(decimal.New(1, 12)) || !decimal.NewFromFloat(total.InexactFloat64()).Equal(total) {
		return "", "", errOpenPlatformInvalid
	}
	return total.StringFixed(2), grant.StringFixed(8), nil
}

func (s *PaymentService) CreatePersonalCheckout(ctx context.Context, owner int64, in PersonalCheckout, ip string) (p PersonalOrder, err error) {
	if owner <= 0 || in.PackageID <= 0 || len(in.Number) < 16 || len(in.Number) > 64 || !openPlatformNumber.MatchString(in.Number) || (in.Method != payment.TypeWxpay && in.Method != payment.TypeAlipay) {
		return p, errOpenPlatformInvalid
	}
	quantity := int64(1)
	if in.Quantity != nil {
		quantity = *in.Quantity
	}
	total, points, err := personalTotals(in.Price, in.Points, quantity)
	if err != nil {
		return p, err
	}
	existing := func() (PersonalOrder, error) {
		var id int64
		var same bool
		e := openPlatformOne(ctx, s.entClient, `SELECT r.order_id, r.package_id=$3 AND o.payment_type=$4 AND o.pay_amount::numeric(20,2)::text=$5 AND r.points::text=$6 AND r.quantity=$7
 FROM personal_points_orders r JOIN payment_orders o ON o.id=r.order_id AND o.user_id=r.owner_id
 WHERE r.owner_id=$1 AND r.request_no=$2`, []any{owner, in.Number, in.PackageID, in.Method, total, points, quantity}, &id, &same)
		if e != nil {
			return PersonalOrder{}, e
		}
		if !same {
			return PersonalOrder{}, errOpenPlatformConflict
		}
		return s.PersonalStatus(ctx, owner, id, false)
	}
	if p, err = existing(); !errors.Is(err, errOpenPlatformNotFound) {
		return p, err
	}
	pkg, err := s.OpenPlatform().Package(ctx, in.PackageID)
	if err != nil {
		return p, err
	}
	if !pkg.Enabled || pkg.Currency != "CNY" || in.Price != pkg.Price || in.Points != pkg.Points {
		return p, errOpenPlatformConflict
	}
	amount, err := decimal.NewFromString(total)
	if err != nil {
		return p, err
	}
	resp, err := s.CreateOrder(ctx, CreateOrderRequest{UserID: owner, OrderType: personalOrderType, PaymentType: in.Method, Amount: amount.InexactFloat64(), ClientIP: ip, personal: &personalSnapshot{pkg: pkg, number: in.Number, quantity: quantity, totalPoints: points}})
	if err != nil {
		if prior, e := existing(); e == nil && prior.Status != OrderStatusFailed {
			return prior, nil
		}
		return p, err
	}
	return s.PersonalStatus(ctx, owner, resp.OrderID, false)
}

// 订单和积分流水在同一事务落账，回调、核验和重试只能成功一次。
func (s *PaymentService) fulfillPersonal(ctx context.Context, id int64) error {
	return s.OpenPlatform().transact(ctx, func(db *dbent.Client) error {
		var done bool
		if err := openPlatformOne(ctx, db, `SELECT r.credited_at IS NOT NULL FROM payment_orders o JOIN personal_points_orders r ON r.order_id=o.id AND r.owner_id=o.user_id WHERE o.id=$1 AND o.order_type='personal_points' AND o.paid_at IS NOT NULL AND o.status IN ('PAID','RECHARGING','FAILED','COMPLETED') FOR UPDATE OF o,r`, []any{id}, &done); err != nil || done {
			return err
		}
		var entry int64
		if err := openPlatformOne(ctx, db, `WITH credited AS (
 UPDATE users u SET points_balance=u.points_balance+r.points,updated_at=now() FROM personal_points_orders r WHERE r.order_id=$1 AND u.id=r.owner_id AND u.deleted_at IS NULL RETURNING u.id,u.points_balance,r.points)
 INSERT INTO points_ledger(user_id,operation_id,kind,amount,balance_after) SELECT id,'personal-recharge:'||$1::bigint,'recharge',points,points_balance FROM credited RETURNING id`, []any{id}, &entry); err != nil {
			return err
		}
		if _, err := db.ExecContext(ctx, "UPDATE personal_points_orders SET credited_at=now() WHERE order_id=$1", id); err != nil {
			return err
		}
		_, err := db.PaymentOrder.UpdateOneID(id).SetStatus(OrderStatusCompleted).SetCompletedAt(time.Now()).ClearFailedAt().ClearFailedReason().Save(ctx)
		return err
	})
}
func holdPersonalRefund(ctx context.Context, db *dbent.Client, p *RefundPlan) error {
	var uid int64
	err := openPlatformOne(ctx, db, `WITH held AS (UPDATE personal_points_orders SET refund_held=true,refund_query_due_at=now()+interval '2 minutes'
 WHERE order_id=$1 AND credited_at IS NOT NULL AND refunded_at IS NULL AND NOT refund_held RETURNING owner_id,points)
 UPDATE users u SET points_reserved=u.points_reserved+h.points FROM held h WHERE u.id=h.owner_id AND u.points_balance-u.points_reserved>=h.points RETURNING u.id`, []any{p.OrderID}, &uid)
	if errors.Is(err, errOpenPlatformNotFound) {
		return errOpenPlatformFunds
	}
	if err != nil {
		return err
	}
	return saveOpenPlatformRefundPending(ctx, db, p.OrderID, map[string]any{"refundAmount": p.RefundAmount, "reason": p.Reason, "deductionHeld": true, "deductionType": payment.DeductionTypeNone})
}
func finishPersonalRefund(ctx context.Context, db *dbent.Client, id int64, success bool) error {
	var uid int64
	err := openPlatformOne(ctx, db, `WITH released AS (UPDATE personal_points_orders SET refund_held=false,refund_query_due_at=NULL,refunded_at=CASE WHEN $2 THEN now() END WHERE order_id=$1 AND refund_held RETURNING owner_id,points)
 UPDATE users u SET points_reserved=u.points_reserved-r.points,points_balance=u.points_balance-CASE WHEN $2 THEN r.points ELSE 0 END,updated_at=now() FROM released r WHERE u.id=r.owner_id AND u.points_reserved>=r.points RETURNING u.id`, []any{id, success}, &uid)
	if err != nil || !success {
		return err
	}
	_, err = db.ExecContext(ctx, `INSERT INTO points_ledger(user_id,operation_id,kind,amount,balance_after) SELECT owner_id,'personal-refund:'||order_id,'refund',-points,u.points_balance FROM personal_points_orders JOIN users u ON owner_id=u.id WHERE order_id=$1`, id)
	return err
}
