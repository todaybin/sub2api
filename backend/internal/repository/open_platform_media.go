// Copyright (c) 2026 WorkMesh. 保留所有权利。
package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

func (r *usageBillingRepository) BeginOpenPlatformVideo(ctx context.Context, task *service.OpenPlatformVideoTask) error {
	raw, err := json.Marshal(task)
	if err != nil {
		return err
	}
	var id string
	err = r.db.QueryRowContext(ctx, `INSERT INTO open_platform_video_tasks(reservation_id,app_id,wallet_id,external_user_id,account_id,snapshot)
 SELECT p.id,$2,$3,$4,$5,$6::jsonb FROM points_reservations p
 WHERE p.id=$1 AND p.state='active' AND p.open_platform_app_id=$2 AND p.open_platform_wallet_id=$3 AND p.external_user_id=$4
 RETURNING reservation_id`, task.ReservationID, task.Scope.AppID, task.Scope.WalletID, task.Scope.ExternalUserID, task.AccountID, string(raw)).Scan(&id)
	return err
}

func (r *usageBillingRepository) AcceptOpenPlatformVideo(ctx context.Context, id, taskID string, pending service.GrokVideoPendingBilling) error {
	raw, err := json.Marshal(pending)
	if err != nil {
		return err
	}
	result, err := r.db.ExecContext(ctx, `UPDATE open_platform_video_tasks SET task_id=$2,state='active',
 snapshot=jsonb_set(snapshot,'{pending}',(snapshot->'pending') || ($3::jsonb - 'created_at')),next_poll_at=now()
 WHERE reservation_id=$1 AND state='submitting'`, id, taskID, string(raw))
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err == nil && count != 1 {
		return service.ErrUsageBillingRequestConflict
	}
	return err
}

func scanOpenPlatformVideo(row rowScanner) (*service.OpenPlatformVideoTask, error) {
	var raw, command []byte
	var task service.OpenPlatformVideoTask
	err := row.Scan(&task.ReservationID, &task.TaskID, &task.State, &raw, &command)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var snapshot service.OpenPlatformVideoTask
	if err = json.Unmarshal(raw, &snapshot); err != nil {
		return nil, err
	}
	if len(command) > 0 && string(command) != "null" {
		snapshot.Command = &service.UsageBillingCommand{}
		if err = json.Unmarshal(command, snapshot.Command); err != nil {
			return nil, err
		}
	}
	snapshot.ReservationID, snapshot.TaskID, snapshot.State = task.ReservationID, task.TaskID, task.State
	return &snapshot, nil
}

func (r *usageBillingRepository) FindOpenPlatformVideo(ctx context.Context, scope service.OpenPlatformBillingScope, taskID string) (*service.OpenPlatformVideoTask, error) {
	task, err := scanOpenPlatformVideo(r.db.QueryRowContext(ctx, `SELECT reservation_id,task_id,state,snapshot,(SELECT command FROM points_reservations p WHERE p.id=reservation_id) FROM open_platform_video_tasks
 WHERE app_id=$1 AND wallet_id=$2 AND external_user_id=$3 AND task_id=$4`, scope.AppID, scope.WalletID, scope.ExternalUserID, taskID))
	if err == nil && task == nil {
		return nil, service.ErrAPIKeyNotFound
	}
	return task, err
}

func (r *usageBillingRepository) ClaimOpenPlatformVideo(ctx context.Context) (*service.OpenPlatformVideoTask, error) {
	return scanOpenPlatformVideo(r.db.QueryRowContext(ctx, `WITH due AS (
 SELECT reservation_id FROM open_platform_video_tasks WHERE state='active' AND next_poll_at<=now()
 ORDER BY next_poll_at LIMIT 1 FOR UPDATE SKIP LOCKED
 ) UPDATE open_platform_video_tasks t SET next_poll_at=now()+interval '3 minutes'
 FROM due WHERE t.reservation_id=due.reservation_id RETURNING t.reservation_id,t.task_id,t.state,t.snapshot,(SELECT command FROM points_reservations p WHERE p.id=t.reservation_id)`))
}

func (r *usageBillingRepository) FinishOpenPlatformVideo(ctx context.Context, id, state string) error {
	if state != "settled" && state != "failed" {
		return service.ErrUsageBillingRequestConflict
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	var reservationState string
	// 与通用结算保持同样的锁顺序。
	if err = tx.QueryRowContext(ctx, "SELECT state FROM points_reservations WHERE id=$1 FOR UPDATE", id).Scan(&reservationState); err != nil {
		return err
	}
	if state == "settled" && reservationState != "settled" {
		return fmt.Errorf("视频预扣 %s 尚未结算", id)
	}
	var current string
	if err = tx.QueryRowContext(ctx, "SELECT state FROM open_platform_video_tasks WHERE reservation_id=$1 FOR UPDATE", id).Scan(&current); err != nil {
		return err
	}
	if current == state {
		return nil
	}
	if current != "active" && !(current == "submitting" && state == "failed") {
		return service.ErrUsageBillingRequestConflict
	}
	if state == "failed" {
		if reservationState != "active" {
			return service.ErrUsageBillingRequestConflict
		}
		_, err = tx.ExecContext(ctx, `WITH released AS (
  UPDATE points_reservations SET state='released' WHERE id=$1 AND state='active'
  RETURNING open_platform_app_id,open_platform_wallet_id,amount
  ) UPDATE open_platform_wallets w SET reserved=w.reserved-r.amount FROM released r
  WHERE w.app_id=r.open_platform_app_id AND w.id=r.open_platform_wallet_id`, id)
		if err != nil {
			return err
		}
	}
	if _, err = tx.ExecContext(ctx, "UPDATE open_platform_video_tasks SET state=$2 WHERE reservation_id=$1", id, state); err != nil {
		return err
	}
	return tx.Commit()
}
