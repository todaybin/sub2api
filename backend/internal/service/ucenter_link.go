// 版权所有 (c) 2026 WorkMesh。保留所有权利。
package service

import (
	"context"
	"errors"
	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/google/uuid"
	"strconv"
	"strings"
	"time"
)

// UCenterIdentity 来自两个已校验的授权结果，Remote 为平台留存的历史编号。
type UCenterIdentity struct {
	UID, Account, Number, External, Receipt string
	Remote                                  int64
}
type UCenterLink struct {
	User      int64
	External  string
	Operation string
	Accepted  time.Time
	Link      string
	Retry     bool
}

var ErrIdentityConflict = errors.New("统一账号与原 AI 账号不一致，请人工核对")

// ErrIdentityPending 表示已验证身份的模型账号尚待注册同步。
var ErrIdentityPending = errors.New("模型账号正在同步，请稍后重新授权")

// preprovisionedUserStatus 只在中心回执确认后由模型账号关联流程激活。
const preprovisionedUserStatus = "ucenter_pending"

// PreprovisionIdentity 只接受已由登记来源站核验的身份。开户和映射在同一事务提交。
func (s *OpenPlatform) PreprovisionIdentity(ctx context.Context, i UCenterIdentity, create func(context.Context, string) (*User, error)) (int64, error) {
	link, err := s.reserveIdentity(ctx, i, "", create, true)
	return link.User, err
}

// ReserveIdentity 核验并锁定本地关联，中心关联在本地事务提交后执行。
func (s *OpenPlatform) ReserveIdentity(ctx context.Context, i UCenterIdentity, existing string) (UCenterLink, error) {
	return s.reserveIdentity(ctx, i, existing, nil, false)
}

// IsDirectMember 限定仅由中心会员流程创建的独立身份。
func IsDirectMember(external string) bool {
	raw, ok := strings.CutPrefix(external, "ucenter:")
	id, e := strconv.ParseInt(raw, 10, 64)
	return ok && e == nil && id > 0 && strconv.FormatInt(id, 10) == raw
}

// ReserveAuthorizedIdentity 仅在 Platform 与中心身份均已核验、用户同意开通后使用。
func (s *OpenPlatform) ReserveAuthorizedIdentity(ctx context.Context, i UCenterIdentity, existing string, create func(context.Context, string) (*User, error)) (UCenterLink, error) {
	if !IsPortalPersonalAccount(i.External) && !(i.External == "ucenter:"+i.UID && i.Remote == 0) {
		return UCenterLink{}, ErrIdentityConflict
	}
	return s.reserveIdentity(ctx, i, existing, create, false)
}

func (s *OpenPlatform) reserveIdentity(ctx context.Context, i UCenterIdentity, existing string, create func(context.Context, string) (*User, error), preprovision bool) (UCenterLink, error) {
	var result UCenterLink
	direct := i.External == "ucenter:"+i.UID && i.Remote == 0 && !preprovision && create != nil
	uid, parseErr := strconv.ParseInt(i.UID, 10, 64)
	if s == nil || parseErr != nil || uid <= 0 || strconv.FormatInt(uid, 10) != i.UID || i.Remote < 0 || i.Account == "" || (!direct && !IsPortalPersonalAccount(i.External) && (preprovision || i.External != "")) {
		return result, ErrIdentityConflict
	}
	tx, err := s.db.Tx(ctx)
	if err != nil {
		return result, err
	}
	defer tx.Rollback()
	db := tx.Client()
	if direct || IsPortalPersonalAccount(i.External) {
		_, err = db.ExecContext(ctx, "INSERT INTO ucenter_user_links(global_uid,account_id,account_no,external_id,operation_id,accepted_at,authorization_started) VALUES($1,$2,$3,$4,$5,now(),$6) ON CONFLICT DO NOTHING", i.UID, i.Account, i.Number, i.External, uuid.NewString(), !preprovision)
		if err != nil {
			return result, err
		}
	}
	var external string
	var authorized bool
	err = openPlatformOne(ctx, db, "SELECT COALESCE(user_id,0),operation_id,accepted_at,COALESCE(link_id::text,''),external_id,authorization_started FROM ucenter_user_links WHERE global_uid=$1 AND account_id=$2 AND (account_no IS NULL OR account_no=$3) AND status IN ('pending','active') FOR UPDATE", []any{i.UID, i.Account, i.Number}, &result.User, &result.Operation, &result.Accepted, &result.Link, &external, &authorized)
	if errors.Is(err, errOpenPlatformNotFound) {
		var conflict bool
		err = openPlatformOne(ctx, db, "SELECT EXISTS (SELECT 1 FROM ucenter_user_links WHERE global_uid=$1 OR account_id=$2 OR external_id=NULLIF($3,''))", []any{i.UID, i.Account, i.External}, &conflict)
		if err != nil {
			return result, err
		}
		if conflict || preprovision || i.Remote > 0 {
			return result, ErrIdentityConflict
		}
		return result, ErrIdentityPending
	}
	if err != nil {
		return result, err
	}
	if i.Receipt != "" && result.Link != "" && i.Receipt != result.Link {
		return result, ErrIdentityConflict
	}
	// 独立开户后首次关联平台，须带有同一中心会员的现行回执，且平台没有另一历史账号。
	if external == "ucenter:"+i.UID && IsPortalPersonalAccount(i.External) && create != nil && !preprovision && i.Remote == 0 && result.User > 0 && result.Link != "" && i.Receipt == result.Link && existing == strconv.FormatInt(result.User, 10) {
		for _, q := range []string{
			"UPDATE users SET external_id=$1,updated_at=now() WHERE id=$2 AND external_id=$3 AND role='user' AND status='active' AND deleted_at IS NULL AND NOT EXISTS(SELECT 1 FROM users WHERE external_id=$1)",
			"UPDATE ucenter_user_links SET external_id=$1,updated_at=now() WHERE user_id=$2 AND external_id=$3 AND status='active'",
		} {
			changed, e := db.ExecContext(ctx, q, i.External, result.User, external)
			if e != nil {
				return result, ErrIdentityConflict
			}
			if n, e := changed.RowsAffected(); e != nil || n != 1 {
				return result, ErrIdentityConflict
			}
		}
		external = i.External
	}
	if (i.External != "" && i.External != external) || (!IsPortalPersonalAccount(external) && external != "ucenter:"+i.UID) {
		return result, ErrIdentityConflict
	}
	result.External = external
	// 外部标识只是业务标记，认领历史用户必须同时核验原本地用户编号。
	var count, found int64
	err = openPlatformOne(ctx, db, "SELECT count(*),COALESCE(min(id),0) FROM (SELECT id FROM users WHERE external_id=$1 LIMIT 2) matches", []any{external}, &count, &found)
	if err != nil {
		return result, err
	}
	if count > 1 || (i.Remote != 0 && found != i.Remote) || (result.User > 0 && found != result.User) || (result.User == 0 && i.Remote == 0 && count != 0) {
		return result, ErrIdentityConflict
	}
	if !preprovision && result.Link != "" && existing == "" {
		return result, ErrIdentityConflict
	}
	result.Retry = !preprovision && authorized && result.User > 0 && result.Link == ""
	if found != 0 {
		if existing != "" && existing != strconv.FormatInt(found, 10) {
			return result, ErrIdentityConflict
		}
		var status string
		err = openPlatformOne(ctx, db, "SELECT status FROM users WHERE id=$1 AND role='user' AND deleted_at IS NULL FOR UPDATE", []any{found}, &status)
		if errors.Is(err, errOpenPlatformNotFound) {
			return result, ErrIdentityConflict
		}
		if err != nil {
			return result, err
		}
		if status != StatusActive && !(status == preprovisionedUserStatus && result.User == found && result.Link == "") {
			return result, ErrIdentityConflict
		}
		result.User = found
	} else {
		if existing != "" {
			return result, ErrIdentityConflict
		}
		if create == nil {
			return result, ErrIdentityPending
		}
		user, err := create(dbent.NewTxContext(ctx, tx), external)
		if err != nil {
			return result, err
		}
		if user == nil || user.ID <= 0 {
			return result, ErrIdentityConflict
		}
		result.User = user.ID
		// 新用户在中心关联确认前均不可登录。
		{
			change, err := db.ExecContext(ctx, "UPDATE users SET status=$2,updated_at=now() WHERE id=$1 AND status='active' AND role='user' AND deleted_at IS NULL", user.ID, preprovisionedUserStatus)
			if err != nil {
				return result, err
			}
			if affected, err := change.RowsAffected(); err != nil || affected != 1 {
				return result, ErrIdentityConflict
			}
		}
	}
	if !preprovision && !authorized {
		err = openPlatformOne(ctx, db, "UPDATE ucenter_user_links SET user_id=$2,account_no=$3,authorization_started=true,accepted_at=now(),updated_at=now() WHERE global_uid=$1 RETURNING accepted_at", []any{i.UID, result.User, i.Number}, &result.Accepted)
	} else if result.Link == "" {
		_, err = db.ExecContext(ctx, "UPDATE ucenter_user_links SET user_id=$2,account_no=$3,updated_at=now() WHERE global_uid=$1", i.UID, result.User, i.Number)
	}
	if err != nil {
		return result, err
	}
	return result, tx.Commit()
}

// RenewPending 仅在中心明确表示旧操作不存在且本次已重新授权后更新凭据。
func (s *OpenPlatform) RenewPending(ctx context.Context, l *UCenterLink) error {
	return openPlatformOne(ctx, s.db, `UPDATE ucenter_user_links SET operation_id=$3,accepted_at=now(),updated_at=now()
    WHERE user_id=$1 AND operation_id=$2 AND status='pending' AND authorization_started RETURNING operation_id,accepted_at`, []any{l.User, l.Operation, uuid.NewString()}, &l.Operation, &l.Accepted)
}

// ActivateIdentity 提交中心关联回执，并在同一事务激活预开用户。
func (s *OpenPlatform) ActivateIdentity(ctx context.Context, i UCenterIdentity, l UCenterLink, link string) error {
	tx, err := s.db.Tx(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	db := tx.Client()
	var id int64
	err = openPlatformOne(ctx, db, "UPDATE ucenter_user_links SET link_id=$1,status='active',updated_at=now() WHERE global_uid=$2 AND account_id=$3 AND user_id=$4 AND external_id=$5 AND (link_id IS NULL OR link_id=$1) AND status IN ('pending','active') AND operation_id=$6 AND authorization_started RETURNING user_id", []any{link, i.UID, i.Account, l.User, l.External, l.Operation}, &id)
	if err != nil {
		return err
	}
	var status string
	err = openPlatformOne(ctx, db, "SELECT status FROM users WHERE id=$1 AND role='user' AND external_id=$2 AND deleted_at IS NULL FOR UPDATE", []any{id, l.External}, &status)
	if err != nil {
		return err
	}
	if status == preprovisionedUserStatus {
		_, err = db.ExecContext(ctx, "UPDATE users SET status='active',updated_at=now() WHERE id=$1", id)
		if err != nil {
			return err
		}
	} else if status != StatusActive {
		return ErrIdentityConflict
	}
	return tx.Commit()
}

func (s *OpenPlatform) LinkedPersonalAccount(ctx context.Context, external string) (int64, string, error) {
	return s.LinkedStationAccount(ctx, external, "", "")
}

// LinkedStationAccount 在同一查询中核对原账号和中心身份，旧接口仅按外部编号查询。
func (s *OpenPlatform) LinkedStationAccount(ctx context.Context, external, uid, number string) (int64, string, error) {
	var global, accountNo string
	var id int64
	var email string
	err := openPlatformOne(ctx, s.db, `SELECT u.id,u.email,l.global_uid::text,COALESCE(l.account_no,'') FROM users u JOIN ucenter_user_links l ON u.id=l.user_id AND u.external_id=l.external_id
 WHERE l.external_id=$1 AND l.status='active' AND u.role='user' AND u.status='active' AND u.deleted_at IS NULL`, []any{external}, &id, &email, &global, &accountNo)
	if err == errOpenPlatformNotFound {
		return 0, "", nil
	}
	if err == nil && (uid != "" || number != "") && (uid == "" || number == "" || uid != global || number != accountNo) {
		return 0, "", ErrIdentityConflict
	}
	return id, email, err
}
