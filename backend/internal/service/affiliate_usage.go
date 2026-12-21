// Copyright (c) 2026 WorkMesh. 保留所有权利。
package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	dbent "github.com/Wei-Shaw/sub2api/ent"
)

type AffiliatePointsSummary struct {
	Available string `json:"available"`
	Frozen    string `json:"frozen"`
	Claimed   string `json:"claimed"`
}

type affiliateUsageRepository interface {
	AffiliatePoints(context.Context, int64) (AffiliatePointsSummary, string, error)
	ClaimAffiliatePoints(context.Context, int64) (string, error)
	WithAffiliateQuotaLock(context.Context, int64, func(context.Context) error) error
}

func (s *AffiliateService) ClaimAffiliatePoints(ctx context.Context, userID int64) (string, error) {
	repo, ok := s.repo.(affiliateUsageRepository)
	if !ok {
		return "", ErrAffiliateQuotaEmpty
	}
	amount, err := repo.ClaimAffiliatePoints(ctx, userID)
	if err == nil {
		s.invalidateAffiliateCaches(ctx, userID)
	}
	return amount, err
}

func (s *PaymentOrderExpiryService) runAffiliateUsageRebates() {
	defer s.wg.Done()
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-s.stopCh:
			return
		case <-ticker.C:
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			err := s.paymentSvc.ProcessAffiliateUsageRebates(ctx)
			cancel()
			if err != nil {
				slog.Warn("消费返利入账失败", "error", err)
			}
		}
	}
}

// 在事务内锁定待处理记录。失败时保留记录，并延迟该条重试以便继续处理其他账单。
func (s *PaymentService) ProcessAffiliateUsageRebates(ctx context.Context) error {
	var processErr error
	for range 100 {
		id, err := applyAffiliateUsageRebate(ctx, s.entClient)
		if err != nil {
			processErr = errors.Join(processErr, err)
			if id == 0 {
				return processErr
			}
			if _, err = s.entClient.ExecContext(ctx, "UPDATE affiliate_usage_rebates SET next_attempt_at=now()+interval '1 minute' WHERE id=$1 AND rebate IS NULL", id); err != nil {
				return errors.Join(processErr, err)
			}
		}
		if id == 0 {
			break
		}
	}
	return processErr
}

func applyAffiliateUsageRebate(ctx context.Context, client *dbent.Client) (int64, error) {
	tx, err := client.Tx(ctx)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	db := tx.Client()
	var id, inviter, invitee int64
	var asset, amount, cap string
	var available, timeSettled time.Time
	err = openPlatformOne(ctx, db, `SELECT id,inviter_id,invitee_id,asset,round(charged*rate/100,8)::text,per_invitee_cap::text,available_at,settled_at
		FROM affiliate_usage_rebates WHERE rebate IS NULL AND next_attempt_at<=now()
		ORDER BY next_attempt_at,id LIMIT 1 FOR UPDATE SKIP LOCKED`, nil, &id, &inviter, &invitee, &asset, &amount, &cap, &available, &timeSettled)
	if err == errOpenPlatformNotFound {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	var profile int64
	err = openPlatformOne(ctx, db, "SELECT user_id FROM user_affiliates WHERE user_id=$1 FOR UPDATE", []any{inviter}, &profile)
	if err == errOpenPlatformNotFound {
		amount = "0"
	} else if err != nil {
		return id, err
	} else {
		query := `SELECT CASE WHEN $4::numeric=0 THEN $3::numeric ELSE greatest(0,least($3::numeric,$4::numeric-COALESCE(sum(amount),0))) END::text
			FROM user_affiliate_ledger WHERE user_id=$1 AND source_user_id=$2 AND action='accrue'`
		if asset == "points" {
			query = `SELECT CASE WHEN $4::numeric=0 THEN $3::numeric ELSE greatest(0,least($3::numeric,$4::numeric-COALESCE(sum(rebate),0))) END::text
				FROM affiliate_usage_rebates WHERE inviter_id=$1 AND invitee_id=$2 AND asset='points' AND rebate>0`
		}
		if err = openPlatformOne(ctx, db, query, []any{inviter, invitee, amount, cap}, &amount); err != nil {
			return id, err
		}
	}
	if asset == "balance" && profile > 0 {
		_, err = db.ExecContext(ctx, `WITH added AS (
		    INSERT INTO user_affiliate_ledger(user_id,source_user_id,action,amount,frozen_until,usage_rebate_id,created_at,updated_at)
		    SELECT $1,$2,'accrue',$3::numeric,CASE WHEN $4::timestamptz>now() THEN $4 END,$5,$6,now() WHERE $3::numeric>0
		    RETURNING amount,frozen_until
		)
		UPDATE user_affiliates SET aff_quota=aff_quota+CASE WHEN added.frozen_until IS NULL THEN added.amount ELSE 0 END,
		    aff_frozen_quota=aff_frozen_quota+CASE WHEN added.frozen_until IS NOT NULL THEN added.amount ELSE 0 END,
		    aff_history_quota=aff_history_quota+added.amount,updated_at=now()
		FROM added WHERE user_id=$1`, inviter, invitee, amount, available, id, timeSettled)
		if err != nil {
			return id, fmt.Errorf("写入余额消费返利 %d: %w", id, err)
		}
	}
	_, err = db.ExecContext(ctx, "UPDATE affiliate_usage_rebates SET rebate=$2::numeric WHERE id=$1", id, amount)
	if err != nil {
		return id, err
	}
	return id, tx.Commit()
}
