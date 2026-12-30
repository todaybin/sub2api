// 版权所有 (c) 2026 WorkMesh。保留所有权利。
package service

import (
	"context"
	"database/sql"
	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/shopspring/decimal"
	"strings"
	"time"
)

type WalletConsent struct {
	App       string `json:"app"`
	AccountNo string `json:"account_no"`
	External  string `json:"external_user_id"`
	Delegated bool   `json:"delegated"`
	Code      string `json:"code,omitempty"`
}

type WalletAuthorization struct {
	Access      string    `json:"access_token,omitempty"`
	Refresh     string    `json:"refresh_token,omitempty"`
	Expires     time.Time `json:"expires_at,omitempty"`
	AccessUntil time.Time `json:"access_until,omitempty"`
	AccountNo   string    `json:"account_no,omitempty"`
}

type LinkedWallet struct {
	AppID     int64      `json:"app_id"`
	App       string     `json:"app"`
	AccountNo string     `json:"account_no"`
	Balance   string     `json:"available"`
	GrantID   int64      `json:"grant_id"`
	Cap       string     `json:"cap"`
	Spent     string     `json:"spent"`
	Expires   *time.Time `json:"expires_at"`
}

func walletSecret(prefix string) (string, string, error) {
	raw, _, e := newOpenPlatformSecret()
	if e != nil {
		return "", "", e
	}
	value := prefix + raw[4:]
	return value, openPlatformSecretHash(value), nil
}

// Only the authenticated application's account-wallet endpoint can read this number.
type OpenPlatformMemberWallet struct {
	OpenPlatformWallet
	AccountNo string `json:"account_no,omitempty"`
}

func (s *OpenPlatform) MemberWallet(ctx context.Context, app, merchant int64) (OpenPlatformMemberWallet, error) {
	var result OpenPlatformMemberWallet
	e := openPlatformOne(ctx, s.db, `SELECT w.id,w.balance::text,w.reserved::text,(w.balance-w.reserved)::text,COALESCE(u.account_no,'')
 FROM open_platform_wallets w LEFT JOIN open_platform_wallet_links l USING(app_id,merchant_id)
 LEFT JOIN ucenter_user_links u ON u.global_uid=l.global_uid AND u.status='active'
 WHERE w.app_id=$1 AND w.merchant_id=$2`, []any{app, merchant}, &result.ID, &result.Balance, &result.Reserved, &result.Available, &result.AccountNo)
	return result, e
}

func (s *OpenPlatform) StartWalletLink(ctx context.Context, app, merchant int64, external string, delegated bool) (string, error) {
	ticket, digest, e := walletSecret("wlt_")
	if e != nil {
		return "", e
	}
	var id int64
	e = openPlatformOne(ctx, s.db, `INSERT INTO open_platform_wallet_requests(app_id,merchant_id,ticket_hash,delegated)
 SELECT app_id,id,$4,$5 FROM open_platform_merchants WHERE app_id=$1 AND id=$2 AND external_user_id=$3 AND account_type='external' AND enabled RETURNING id`, []any{app, merchant, external, digest, delegated}, &id)
	if e != nil {
		return "", e
	}
	_, _ = s.db.ExecContext(ctx, "DELETE FROM open_platform_wallet_requests WHERE expires_at<now()")
	return ticket, nil
}

// The user must return the one-time code through the original signed-in member account.
func (s *OpenPlatform) ConfirmWalletLink(ctx context.Context, user int64, family, ticket, cap string, approve bool) (WalletConsent, error) {
	var v WalletConsent
	if !s.ActiveUCSession(ctx, user, family) {
		return v, errOpenPlatformNotFound
	}
	var id int64
	e := openPlatformOne(ctx, s.db, `SELECT r.id,a.name,l.account_no,m.external_user_id,r.delegated
 FROM open_platform_wallet_requests r JOIN open_platform_applications a ON a.id=r.app_id
 JOIN open_platform_merchants m ON m.id=r.merchant_id AND m.app_id=a.id
 JOIN ucenter_user_links l ON l.user_id=$2 AND l.status='active'
 WHERE r.ticket_hash=$1 AND r.expires_at>now() AND r.code_hash IS NULL AND m.enabled AND a.status='active'`, []any{openPlatformSecretHash(ticket), user}, &id, &v.App, &v.AccountNo, &v.External, &v.Delegated)
	if e != nil || !approve {
		return v, e
	}
	if v.Delegated {
		n, err := decimal.NewFromString(cap)
		if err != nil || n.Exponent() < -8 || n.Exponent() > 15 || !n.IsPositive() || n.GreaterThanOrEqual(decimal.New(1, 16)) {
			return v, errOpenPlatformInvalid
		}
		cap = n.StringFixed(8)
	} else {
		cap = "0"
	}
	code, digest, e := walletSecret("wlc_")
	if e != nil {
		return v, e
	}
	e = openPlatformOne(ctx, s.db, `UPDATE open_platform_wallet_requests SET code_hash=$2,global_uid=(SELECT global_uid FROM ucenter_user_links WHERE user_id=$3 AND status='active'),session_family=$4,cap=$5::numeric WHERE id=$1 AND code_hash IS NULL AND expires_at>now() RETURNING id`, []any{id, digest, user, family, cap}, &id)
	if e == nil {
		v.Code = code
	}
	return v, e
}

func (s *OpenPlatform) CompleteWalletLink(ctx context.Context, app, merchant int64, external, code string, delegated bool) (WalletAuthorization, error) {
	var out WalletAuthorization
	err := s.transact(ctx, func(db *dbent.Client) error {
		m, e := openPlatformAccount(ctx, db, app, merchant, true)
		if e != nil {
			return e
		}
		if !m.Enabled || m.ExternalUserID != external {
			return errOpenPlatformNotFound
		}
		var uid, cap, family string
		e = openPlatformOne(ctx, db, `DELETE FROM open_platform_wallet_requests WHERE app_id=$1 AND merchant_id=$2 AND code_hash=$3 AND expires_at>now() AND delegated=$4 RETURNING global_uid,cap::text,session_family`, []any{app, merchant, openPlatformSecretHash(code), delegated}, &uid, &cap, &family)
		if e != nil {
			return e
		}
		var user int64
		if e = openPlatformOne(ctx, db, "SELECT account_no,user_id FROM ucenter_user_links WHERE global_uid=$1 AND status='active' FOR SHARE", []any{uid}, &out.AccountNo, &user); e != nil {
			return e
		}
		if !s.ActiveUCSession(ctx, user, family) {
			return errOpenPlatformNotFound
		}
		_, e = db.ExecContext(ctx, `INSERT INTO open_platform_wallet_links(app_id,merchant_id,global_uid) VALUES($1,$2,$3) ON CONFLICT DO NOTHING`, app, merchant, uid)
		if e != nil {
			return e
		}
		var linked string
		if e = openPlatformOne(ctx, db, "SELECT global_uid FROM open_platform_wallet_links WHERE app_id=$1 AND merchant_id=$2", []any{app, merchant}, &linked); e != nil || linked != uid {
			return errOpenPlatformConflict
		}
		if !delegated {
			return nil
		}
		if _, e = openPlatformWallet(ctx, db, app, merchant, true); e != nil {
			return e
		}
		if _, e = db.ExecContext(ctx, "UPDATE open_platform_wallet_grants SET revoked_at=now() WHERE app_id=$1 AND merchant_id=$2 AND revoked_at IS NULL", app, merchant); e != nil {
			return e
		}
		var hash, refresh string
		out.Access, hash, e = walletSecret("owa_")
		if e != nil {
			return e
		}
		out.Refresh, refresh, e = walletSecret("owr_")
		if e != nil {
			return e
		}
		return openPlatformOne(ctx, db, `INSERT INTO open_platform_wallet_grants(app_id,merchant_id,session_family,cap,access_hash,refresh_hash) VALUES($1,$2,$3,$4::numeric,$5,$6) RETURNING expires_at,access_until`, []any{app, merchant, family, cap, hash, refresh}, &out.Expires, &out.AccessUntil)
	})
	if err != nil {
		return WalletAuthorization{}, err
	}
	return out, nil
}

func (s *OpenPlatform) LinkedWallets(ctx context.Context, user int64) ([]LinkedWallet, error) {
	return openPlatformList(ctx, s.db, `SELECT a.id,a.name,u.account_no,(w.balance-w.reserved)::text,COALESCE(g.id,0),COALESCE(g.cap,0)::text,COALESCE(g.spent,0)::text,g.expires_at
 FROM open_platform_wallet_links l JOIN ucenter_user_links u USING(global_uid)
 JOIN open_platform_applications a ON a.id=l.app_id JOIN open_platform_wallets w ON w.app_id=l.app_id AND w.merchant_id=l.merchant_id
 LEFT JOIN open_platform_wallet_grants g ON g.app_id=l.app_id AND g.merchant_id=l.merchant_id AND g.revoked_at IS NULL AND g.expires_at>now()
 WHERE u.user_id=$1 AND u.status='active' ORDER BY a.id`, []any{user}, func(rows *sql.Rows, w *LinkedWallet) error {
		return rows.Scan(&w.AppID, &w.App, &w.AccountNo, &w.Balance, &w.GrantID, &w.Cap, &w.Spent, &w.Expires)
	})
}

func (s *OpenPlatform) LinkedLedger(ctx context.Context, user, app, before int64) ([]OpenPlatformLedgerEntry, error) {
	var merchant int64
	e := openPlatformOne(ctx, s.db, "SELECT merchant_id FROM open_platform_wallet_links l JOIN ucenter_user_links u USING(global_uid) WHERE u.user_id=$1 AND u.status='active' AND l.app_id=$2", []any{user, app}, &merchant)
	if e != nil {
		return nil, e
	}
	return s.Ledger(ctx, app, merchant, before)
}

func (s *OpenPlatform) RevokeWalletGrant(ctx context.Context, user, id int64) error {
	return openPlatformOne(ctx, s.db, `UPDATE open_platform_wallet_grants g SET revoked_at=now() FROM open_platform_wallet_links l JOIN ucenter_user_links u USING(global_uid) WHERE u.user_id=$1 AND g.id=$2 AND g.app_id=l.app_id AND g.merchant_id=l.merchant_id RETURNING g.id`, []any{user, id}, &id)
}

func IsWalletAccess(value string) bool { return len(value) == 68 && strings.HasPrefix(value, "owa_") }
