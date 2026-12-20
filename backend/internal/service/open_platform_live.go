// Copyright (c) 2026 WorkMesh. 保留所有权利。
package service

import (
	"context"
	"log/slog"
	"math"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service/speech"
)

type OpenPlatformLiveCharge struct {
	ReservationID                     string
	UserID, KeyID, GroupID, AccountID int64
	ExchangeRate                      float64
	Model                             string
	Price                             speech.Model
	StartedAt, ExpiresAt, EndedAt     time.Time
}

type openPlatformLiveStore interface {
	SaveOpenPlatformLive(context.Context, *OpenPlatformLiveCharge) error
	ObserveOpenPlatformLive(context.Context, string) error
	EndOpenPlatformLive(context.Context, string, bool) error
	ClaimOpenPlatformLive(context.Context) (*OpenPlatformLiveCharge, error)
	FinishOpenPlatformLive(context.Context, string) error
}

func (s *OpenAIGatewayService) openPlatformLiveStore() openPlatformLiveStore {
	repo := s.usageBillingRepo
	if wrapped, ok := repo.(*UsageBillingLaneCombiner); ok {
		repo = wrapped.repo
	}
	store, _ := repo.(openPlatformLiveStore)
	return store
}

type openPlatformLivePriceKey struct{}

func (s *OpenAIGatewayService) ReserveOpenPlatformLive(ctx context.Context, key *APIKey, requestedModel string) (context.Context, func(), error) {
	if s.billingCacheService == nil || s.openPlatformLiveStore() == nil || s.settingService == nil {
		return ctx, nil, ErrBillingServiceUnavailable
	}
	perMinute := 1000.0
	price := speech.Model{PointsPerMinute: &perMinute}
	models, err := s.SpeechModels(ctx, key)
	if err != nil {
		return ctx, nil, err
	}
	for _, model := range models {
		if model.ID == requestedModel && model.Kind == "tts" && model.EffectiveMode() == speech.ModeRealtime && model.DurationPricing() {
			price = model
			break
		}
	}
	points, err := price.DurationPoints(0, s.liveMaxSessionDuration().Seconds())
	if err != nil || points <= 0 {
		return ctx, nil, ErrBillingServiceUnavailable
	}
	paymentCtx, done, selected, err := s.billingCacheService.ReserveSpeechPointsPayment(ctx, key, points)
	if err != nil {
		return ctx, nil, err
	}
	if !selected {
		return ctx, nil, ErrBillingServiceUnavailable
	}
	return context.WithValue(paymentCtx, openPlatformLivePriceKey{}, price), done, nil
}

func (s *OpenAIGatewayService) saveOpenPlatformLive(ctx context.Context, record *LiveCallRecord) error {
	scope, ok := OpenPlatformBillingFromContext(ctx)
	if !ok {
		return nil
	}
	payment := PointsPaymentFromContext(ctx)
	price, ok := ctx.Value(openPlatformLivePriceKey{}).(speech.Model)
	store := s.openPlatformLiveStore()
	if !ok || payment == nil || store == nil {
		return ErrBillingServiceUnavailable
	}
	charge := &OpenPlatformLiveCharge{ReservationID: payment.ID, UserID: record.UserID, KeyID: record.APIKeyID,
		GroupID: record.GroupID, AccountID: record.AccountID, ExchangeRate: payment.Rate, Model: record.Model, Price: price,
		StartedAt: record.CreatedAt, ExpiresAt: record.ExpiresAt}
	save, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err := store.SaveOpenPlatformLive(save, charge); err != nil {
		return err
	}
	record.OpenPlatform = &scope
	record.PointsReservationID = payment.ID
	return nil
}

func (s *OpenAIGatewayService) observeOpenPlatformLive(record *LiveCallRecord, upstream liveFrameConn) {
	if record.PointsReservationID == "" {
		return
	}
	pinger, ok := upstream.(interface{ Ping(context.Context) error })
	store := s.openPlatformLiveStore()
	if !ok || store == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if pinger.Ping(ctx) != nil {
		return
	}
	if err := store.ObserveOpenPlatformLive(ctx, record.PointsReservationID); err != nil {
		slog.Warn("记录开放平台通话存活时间失败", "reservation_id", record.PointsReservationID, "error", err)
	}
}

func (s *OpenAIGatewayService) endOpenPlatformLive(record *LiveCallRecord, confirmed bool) {
	if record.PointsReservationID == "" {
		return
	}
	store := s.openPlatformLiveStore()
	if store == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := store.EndOpenPlatformLive(ctx, record.PointsReservationID, confirmed); err != nil {
		slog.Warn("记录开放平台通话结束失败", "reservation_id", record.PointsReservationID, "error", err)
	}
}

func (s *OpenAIGatewayService) reconcileOpenPlatformLive(ctx context.Context) error {
	store := s.openPlatformLiveStore()
	if store == nil {
		return nil
	}
	for range 10 {
		charge, err := store.ClaimOpenPlatformLive(ctx)
		if err != nil {
			return err
		}
		if charge == nil {
			return nil
		}
		if err = s.settleOpenPlatformLive(ctx, store, charge); err != nil {
			slog.Warn("恢复开放平台实时通话结算失败", "reservation_id", charge.ReservationID, "error", err)
		}
	}
	return nil
}

func (s *OpenAIGatewayService) settleOpenPlatformLive(ctx context.Context, store openPlatformLiveStore, charge *OpenPlatformLiveCharge) error {
	seconds := QuantizeUsageBillingAmount(math.Max(0, charge.EndedAt.Sub(charge.StartedAt).Seconds()))
	points, err := charge.Price.DurationPoints(0, seconds)
	if err != nil {
		return err
	}
	command := &UsageBillingCommand{RequestID: "live:" + charge.ReservationID, APIKeyID: charge.KeyID, UserID: charge.UserID,
		AccountID: charge.AccountID, Model: charge.Model, BillingType: BillingTypePoints, MediaType: "audio",
		PointsReservationID: charge.ReservationID, PointsGroupID: charge.GroupID, PointsPerUSD: charge.ExchangeRate, SpeechPoints: &points,
		MediaMetadata: map[string]any{"mode": "live", "actual_seconds": seconds, "billable_seconds": charge.Price.BillableSeconds(seconds),
			"points_per_minute": charge.Price.PointsPerMinute, "minimum_billable_seconds": charge.Price.MinimumSeconds()}}
	if _, err = s.usageBillingRepo.Apply(ctx, command); err != nil {
		return err
	}
	return store.FinishOpenPlatformLive(ctx, charge.ReservationID)
}
