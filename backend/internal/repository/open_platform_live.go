// Copyright (c) 2026 WorkMesh. 保留所有权利。
package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

func (r *usageBillingRepository) SaveOpenPlatformLive(ctx context.Context, c *service.OpenPlatformLiveCharge) error {
	raw, err := json.Marshal(c)
	if err != nil {
		return err
	}
	var id string
	return r.db.QueryRowContext(ctx, `INSERT INTO open_platform_live_sessions(reservation_id,snapshot,started_at,observed_at,expires_at)
 SELECT id,$2::jsonb,$3,$3,$4 FROM points_reservations WHERE id=$1 AND state='active' AND open_platform_app_id IS NOT NULL
 RETURNING reservation_id`, c.ReservationID, string(raw), c.StartedAt, c.ExpiresAt).Scan(&id)
}

func (r *usageBillingRepository) ObserveOpenPlatformLive(ctx context.Context, id string) error {
	_, err := r.db.ExecContext(ctx, `UPDATE open_platform_live_sessions SET observed_at=GREATEST(observed_at,LEAST(expires_at,now()))
 WHERE reservation_id=$1 AND ended_at IS NULL`, id)
	return err
}

func (r *usageBillingRepository) EndOpenPlatformLive(ctx context.Context, id string, confirmed bool) error {
	_, err := r.db.ExecContext(ctx, `UPDATE open_platform_live_sessions SET
 ended_at=CASE WHEN $2 THEN GREATEST(observed_at,LEAST(expires_at,now())) ELSE observed_at END,due_at=now()
 WHERE reservation_id=$1 AND ended_at IS NULL`, id, confirmed)
	return err
}

func (r *usageBillingRepository) ClaimOpenPlatformLive(ctx context.Context) (*service.OpenPlatformLiveCharge, error) {
	var charge service.OpenPlatformLiveCharge
	var raw []byte
	var end sql.NullTime
	err := r.db.QueryRowContext(ctx, `WITH due AS (
 SELECT reservation_id FROM open_platform_live_sessions WHERE NOT settled AND due_at<=now()
 AND (ended_at IS NOT NULL OR expires_at<=now()) ORDER BY due_at LIMIT 1 FOR UPDATE SKIP LOCKED
 ) UPDATE open_platform_live_sessions s SET due_at=now()+interval '2 minutes',
 ended_at=COALESCE(s.ended_at,s.observed_at)
 FROM due WHERE s.reservation_id=due.reservation_id RETURNING s.snapshot,s.ended_at`).Scan(&raw, &end)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if err = json.Unmarshal(raw, &charge); err != nil {
		return nil, err
	}
	charge.EndedAt = end.Time
	return &charge, nil
}

func (r *usageBillingRepository) FinishOpenPlatformLive(ctx context.Context, id string) error {
	_, err := r.db.ExecContext(ctx, `UPDATE open_platform_live_sessions s SET settled=true
 FROM points_reservations p WHERE p.id=s.reservation_id AND p.state='settled' AND s.reservation_id=$1`, id)
	return err
}
