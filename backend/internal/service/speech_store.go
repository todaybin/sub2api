// Copyright (c) 2026 WorkMesh. 保留所有权利。
package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/Wei-Shaw/sub2api/internal/service/speech"
	"time"

	"github.com/shopspring/decimal"
)

const speechSettingsKey = "workmesh_speech_models_v1"

type SpeechSessionRecord struct {
	ID                           string `json:"id"`
	APIKeyID, UserID, GroupID    int64
	RequestID, TicketHash, State string
	Language                     string       `json:"language"`
	Model                        speech.Model `json:"model"`
	CreatedAt, ExpiresAt         time.Time
	OpenPlatform                 *OpenPlatformBillingScope `json:"-"`
}
type SpeechMeterRecord struct {
	ID                string               `json:"id"`
	SessionID         string               `json:"sessionId"`
	ReservationID     string               `json:"-"`
	Quantity          float64              `json:"quantity"`
	Points            float64              `json:"points"`
	Unit              string               `json:"unit"`
	State             string               `json:"state"`
	SupplierState     string               `json:"supplierState"`
	ProviderRequestID string               `json:"providerRequestId"`
	Command           *UsageBillingCommand `json:"-"`
}

// SetBillingCommand 统一构造在线、恢复和人工结算的账务指令。
func (m *SpeechMeterRecord) SetBillingCommand(model speech.Model, key, user, group int64, rate, prior float64) error {
	var cost float64
	var directPoints *float64
	if model.DurationPricing() {
		points, err := model.DurationPoints(prior, m.Quantity)
		if err != nil {
			return err
		}
		if rate <= 0 {
			return ErrBillingServiceUnavailable
		}
		m.Points = points
		directPoints = &points
		// API Key 配额和原有报表使用内部金额单位，钱包扣款取直接积分。
		cost, _ = decimal.NewFromFloat(points).DivRound(decimal.NewFromFloat(rate), 8).Float64()
	} else {
		var err error
		cost, err = model.Cost(m.Quantity)
		if err != nil {
			return err
		}
		m.Points = PointsCost(cost, rate)
	}
	m.Command = &UsageBillingCommand{
		RequestID: m.ID, APIKeyID: key, UserID: user, AccountID: model.AccountID,
		Model: model.ID, BillingType: BillingTypePoints, MediaType: "audio",
		PointsReservationID: m.ReservationID, PointsGroupID: group, PointsPerUSD: rate,
		PointsCostUSD: cost, SpeechPoints: directPoints, APIKeyQuotaCost: cost, APIKeyRateLimitCost: cost,
	}
	return nil
}

type SpeechStore interface {
	CreateSpeechSession(context.Context, *SpeechSessionRecord) error
	RedeemSpeechSession(ctx context.Context, hash, id, kind, mode string) (*SpeechSessionRecord, error)
	PinSpeechAccount(context.Context, string, int64) error
	GetSpeechSession(context.Context, string, int64) (*SpeechSessionRecord, error)
	EndSpeechSession(context.Context, string, string) error
	PutSpeechMeter(context.Context, *SpeechMeterRecord) error
	ListSpeechMeters(context.Context, string) ([]SpeechMeterRecord, error)
	RecoverSpeechBilling(context.Context) error
	CompareSpeechModels(context.Context, string, string) error
	ListUserSpeech(context.Context, int64, string) ([]map[string]any, error)
}

func (s *SettingService) SpeechModels(ctx context.Context) ([]speech.Model, error) {
	if s == nil || s.settingRepo == nil {
		return nil, speech.ErrUnavailable
	}
	raw, err := s.settingRepo.GetValue(ctx, speechSettingsKey)
	if errors.Is(err, ErrSettingNotFound) {
		return []speech.Model{}, nil
	}
	if err != nil {
		return nil, err
	}
	var models []speech.Model
	if json.Unmarshal([]byte(raw), &models) != nil || len(models) > 100 {
		return nil, fmt.Errorf("SPEECH_CONFIG_INVALID")
	}
	return models, nil
}
func (s *SettingService) SetSpeechModels(ctx context.Context, models []speech.Model) error {
	if len(models) > 100 {
		return fmt.Errorf("SPEECH_CONFIG_INVALID")
	}
	defaults := map[string]bool{}
	seen := map[string]bool{}
	for _, m := range models {
		if err := m.Validate(); err != nil {
			return err
		}
		if m.Default {
			capability := m.Kind + ":" + m.EffectiveMode()
			if defaults[capability] {
				return fmt.Errorf("SPEECH_DEFAULT_INVALID")
			}
			defaults[capability] = true
		}
		if seen[m.ID] {
			return fmt.Errorf("语音服务重复")
		}
		seen[m.ID] = true
	}
	raw, err := json.Marshal(models)
	if err != nil {
		return err
	}
	return s.settingRepo.Set(ctx, speechSettingsKey, string(raw))
}
func (s *OpenAIGatewayService) SpeechStore() (SpeechStore, error) {
	repo := s.usageBillingRepo
	// 生产环境通过账务通道合并扣费，语音记录由底层仓储直接处理。
	if lane, ok := repo.(*UsageBillingLaneCombiner); ok && lane != nil {
		repo = lane.repo
	}
	store, ok := repo.(SpeechStore)
	if !ok {
		return nil, speech.ErrUnavailable
	}
	return store, nil
}
func (s *OpenAIGatewayService) SpeechModels(ctx context.Context, key *APIKey) ([]speech.Model, error) {
	all, err := s.settingService.SpeechModels(ctx)
	if err != nil {
		return nil, err
	}
	result := []speech.Model{}
	for _, m := range all {
		if SpeechBillingGroup(key, m, 0) != nil {
			result = append(result, m)
		}
	}
	return result, nil
}

// SpeechBillingGroup 按 Key 的已授权分组顺序选择语音计费分组，指定分组时只复核该分组。
func SpeechBillingGroup(key *APIKey, model speech.Model, groupID int64) *Group {
	if key == nil {
		return nil
	}
	groups := []*Group{key.Group}
	if key.RoutingMode == "smart" {
		groups = key.SmartGroups
	}
	for _, group := range groups {
		if group == nil || (groupID != 0 && group.ID != groupID) || !group.IsActive() || !group.AllowPointsBilling ||
			!model.Allows(group.ID) || (group.ModelAllowlistEnabled() && !group.ModelAllowlist.Allows(model.ID)) {
			continue
		}
		return group
	}
	return nil
}

type SpeechSupplier struct {
	ID          int64
	Credentials speech.Credentials
}

// SpeechSuppliers 批量读取账号凭据，并按配置顺序返回可用账号。
func (s *OpenAIGatewayService) SpeechSuppliers(ctx context.Context, model speech.Model) (speech.Adapter, []SpeechSupplier, error) {
	var adapter speech.Adapter
	switch model.Provider {
	case "aliyun":
		adapter = speech.Aliyun{}
	case "volcengine":
		adapter = speech.Volcengine{}
	default:
		return nil, nil, speech.ErrUnavailable
	}
	ids := model.SupplierAccountIDs()
	accounts, err := s.accountRepo.GetByIDs(ctx, ids)
	if err != nil {
		return nil, nil, err
	}
	byID := make(map[int64]*Account, len(accounts))
	for _, account := range accounts {
		byID[account.ID] = account
	}
	suppliers := make([]SpeechSupplier, 0, len(ids))
	for _, id := range ids {
		if credentials, err := speechCredentialsFor(byID[id], model); err == nil {
			suppliers = append(suppliers, SpeechSupplier{ID: id, Credentials: credentials})
		}
	}
	return adapter, suppliers, nil
}
func SpeechConfigVersion(models []speech.Model) string {
	normalized := append([]speech.Model{}, models...)
	for i := range normalized {
		if normalized[i].DurationPricing() {
			minimum := normalized[i].MinimumSeconds()
			normalized[i].MinimumBillableSeconds = &minimum
		}
		legacy := normalized[i]
		legacy.Mode = ""
		if normalized[i].EffectiveMode() == legacy.EffectiveMode() {
			normalized[i].Mode = ""
		}
	}
	raw, _ := json.Marshal(normalized)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}
func (s *OpenAIGatewayService) SetSpeechModels(ctx context.Context, m []speech.Model, expected string) error {
	old, e := s.settingService.SpeechModels(ctx)
	if e != nil {
		return e
	}
	if SpeechConfigVersion(old) != expected {
		return fmt.Errorf("SPEECH_CONFIG_CONFLICT")
	}
	defaults := map[string]bool{}
	seen := map[string]bool{}
	previous := make(map[string]speech.Model, len(old))
	for _, model := range old {
		previous[model.ID] = model
	}
	if len(m) > 100 {
		return fmt.Errorf("SPEECH_CONFIG_INVALID")
	}
	for _, v := range m {
		if e = v.Validate(); e != nil {
			return e
		}
		if v.Default {
			capability := v.Kind + ":" + v.EffectiveMode()
			if defaults[capability] {
				return fmt.Errorf("SPEECH_DEFAULT_INVALID")
			}
			defaults[capability] = true
		}
		if seen[v.ID] {
			return fmt.Errorf("SPEECH_CONFIG_INVALID")
		}
		seen[v.ID] = true
		oldModel, exists := previous[v.ID]
		if err := s.validateSpeechBindings(ctx, v, oldModel, exists); err != nil {
			return err
		}
		if s.settingService.defaultSubGroupReader == nil {
			return fmt.Errorf("SPEECH_GROUP_UNAVAILABLE")
		}
		for _, group := range v.Groups {
			g, e := s.settingService.defaultSubGroupReader.GetByID(ctx, group)
			if e != nil || g == nil || !g.AllowPointsBilling {
				return fmt.Errorf("SPEECH_GROUP_INVALID")
			}
		}
		for _, o := range old {
			if v.ID == o.ID && v.Version == o.Version {
				a, b := v, o
				a.Mode, b.Mode = a.EffectiveMode(), b.EffectiveMode()
				if a.DurationPricing() && b.DurationPricing() {
					amin, bmin := a.MinimumSeconds(), b.MinimumSeconds()
					a.MinimumBillableSeconds, b.MinimumBillableSeconds = &amin, &bmin
				}
				a.Default, b.Default = false, false
				a.Enabled = false
				b.Enabled = false
				a.Groups = nil
				b.Groups = nil
				a.Label, b.Label = "", ""
				a.AccountID, b.AccountID = 0, 0
				a.AccountIDs, b.AccountIDs = nil, nil
				x, _ := json.Marshal(a)
				y, _ := json.Marshal(b)
				if string(x) != string(y) {
					return fmt.Errorf("SPEECH_PRICE_VERSION_REQUIRED")
				}
			}
		}
	}
	before, e := s.settingService.settingRepo.GetValue(ctx, speechSettingsKey)
	if errors.Is(e, ErrSettingNotFound) {
		before = ""
	} else if e != nil {
		return e
	}
	// 校验实际 CAS 前像，防止校验期间另一管理员已修改配置。
	var current []speech.Model
	if before == "" {
		current = []speech.Model{}
	} else if json.Unmarshal([]byte(before), &current) != nil {
		return fmt.Errorf("SPEECH_CONFIG_INVALID")
	}
	if SpeechConfigVersion(current) != expected {
		return fmt.Errorf("SPEECH_CONFIG_CONFLICT")
	}
	body, _ := json.Marshal(m)
	store, e := s.SpeechStore()
	if e != nil {
		return e
	}
	return store.CompareSpeechModels(ctx, before, string(body))
}
func (s *OpenAIGatewayService) AllSpeechModels(ctx context.Context) ([]speech.Model, error) {
	return s.settingService.SpeechModels(ctx)
}

// SpeechSettle 同步复用原积分仓储；先保存可恢复命令，再进入已有幂等账务事务。
func (s *OpenAIGatewayService) SpeechSettle(ctx context.Context, meter *SpeechMeterRecord, cmd *UsageBillingCommand) error {
	store, err := s.SpeechStore()
	if err != nil {
		return err
	}
	meter.Command = cmd
	meter.State = "ready"
	if err = store.PutSpeechMeter(ctx, meter); err != nil {
		return err
	}
	_, err = s.usageBillingRepo.Apply(ctx, cmd)
	if err != nil {
		return err
	}
	meter.State = "settled"
	return store.PutSpeechMeter(ctx, meter)
}
