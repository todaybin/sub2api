// Copyright (c) 2026 WorkMesh. 保留所有权利。
package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
	"time"

	dbent "github.com/Wei-Shaw/sub2api/ent"
)

type OpenPlatformVideoRecovery struct {
	ReservationID  string          `json:"reservation_id"`
	TaskID         *string         `json:"task_id"`
	AccountID      int64           `json:"account_id"`
	ExternalUserID string          `json:"external_user_id"`
	State          string          `json:"state"`
	ReservedPoints string          `json:"reserved_points"`
	CreatedAt      time.Time       `json:"created_at"`
	Reconciliation json.RawMessage `json:"reconciliation"`
}

type OpenPlatformVideoResolution struct {
	TaskID           string `json:"task_id"`
	FailureConfirmed bool   `json:"failure_confirmed"`
	Reason           string `json:"reason"`
}

func (s *OpenPlatform) VideoRecoveryTasks(ctx context.Context, appID int64, before string) ([]OpenPlatformVideoRecovery, error) {
	return openPlatformList(ctx, s.db, `SELECT v.reservation_id,v.task_id,v.account_id,v.external_user_id,v.state,
 CASE WHEN p.state IN ('active','pending') THEN p.amount ELSE 0 END::text,p.created_at,v.reconciliation
 FROM open_platform_video_tasks v JOIN points_reservations p ON p.id=v.reservation_id
 WHERE v.app_id=$1 AND ($2='' OR v.reservation_id<$2)
 ORDER BY v.reservation_id DESC LIMIT 100`, []any{appID, before}, func(row *sql.Rows, item *OpenPlatformVideoRecovery) error {
		return row.Scan(&item.ReservationID, &item.TaskID, &item.AccountID, &item.ExternalUserID, &item.State, &item.ReservedPoints, &item.CreatedAt, &item.Reconciliation)
	})
}

// 管理员根据供应商后台核对未知提交，绑定真实任务或确认未创建后释放冻结。
func (s *OpenPlatform) ResolveVideo(ctx context.Context, appID int64, id string, input OpenPlatformVideoResolution) error {
	input.Reason = strings.TrimSpace(input.Reason)
	hasTaskID := input.TaskID != ""
	if id == "" || len(id) > 128 || input.Reason == "" || len([]rune(input.Reason)) > 500 || hasTaskID == input.FailureConfirmed {
		return errOpenPlatformInvalid
	}
	if input.TaskID != "" {
		if err := validateUpstreamPathSegment("视频任务编号", input.TaskID); err != nil {
			return errOpenPlatformInvalid
		}
	}
	return s.transact(ctx, func(db *dbent.Client) error {
		var state string
		if err := openPlatformOne(ctx, db, `SELECT state FROM points_reservations p WHERE id=$1
   AND EXISTS(SELECT 1 FROM open_platform_video_tasks v WHERE v.reservation_id=p.id AND v.app_id=$2) FOR UPDATE`,
			[]any{id, appID}, &state); err != nil {
			return err
		}
		var snapshot, reconciliation []byte
		var current string
		if err := openPlatformOne(ctx, db, "SELECT state,snapshot,reconciliation FROM open_platform_video_tasks WHERE reservation_id=$1 AND app_id=$2 FOR UPDATE",
			[]any{id, appID}, &current, &snapshot, &reconciliation); err != nil {
			return err
		}
		if current != "submitting" {
			var previous OpenPlatformVideoResolution
			if err := json.Unmarshal(reconciliation, &previous); err != nil {
				return err
			}
			if previous == input {
				return nil
			}
			return errOpenPlatformConflict
		}
		if state != "active" {
			return errOpenPlatformConflict
		}
		var task OpenPlatformVideoTask
		if err := json.Unmarshal(snapshot, &task); err != nil {
			return err
		}
		detail, err := json.Marshal(input)
		if err != nil {
			return err
		}
		if input.FailureConfirmed {
			if _, err = db.ExecContext(ctx, `WITH released AS (
    UPDATE points_reservations SET state='released' WHERE id=$1 AND state='active'
    RETURNING open_platform_app_id,open_platform_wallet_id,amount
   ) UPDATE open_platform_wallets w SET reserved=w.reserved-r.amount FROM released r
    WHERE w.app_id=r.open_platform_app_id AND w.id=r.open_platform_wallet_id`, id); err != nil {
				return err
			}
			_, err = db.ExecContext(ctx, "UPDATE open_platform_video_tasks SET state='failed',reconciliation=$2::jsonb WHERE reservation_id=$1", id, string(detail))
			return err
		}
		taskID := input.TaskID
		if task.Endpoint.IsSeedance() {
			taskID = SeedanceTaskKey(strings.TrimPrefix(taskID, "seedance:"))
		}
		_, err = db.ExecContext(ctx, `UPDATE open_platform_video_tasks SET state='active',task_id=$2,
   reconciliation=$3::jsonb,next_poll_at=now() WHERE reservation_id=$1`, id, taskID, string(detail))
		return err
	})
}
