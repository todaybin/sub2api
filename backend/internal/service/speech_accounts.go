// Copyright (c) 2026 WorkMesh. 保留所有权利。
package service

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
	"github.com/Wei-Shaw/sub2api/internal/service/speech"
)

const (
	speechAliyunNLS       = "speech_aliyun_nls"
	speechAliyunDashScope = "speech_aliyun_dashscope"
	speechAliyunCosyVoice = "speech_aliyun_cosyvoice"
	speechVolcengine      = "speech_volcengine"
)

var (
	ErrSpeechCredentials     = errors.New("SPEECH_CREDENTIALS_INVALID")
	ErrSpeechAccountConflict = errors.New("SPEECH_ACCOUNT_CONFLICT")
)

type SpeechAccountRepository interface {
	ListSpeechAccounts(context.Context, pagination.PaginationParams, []string, bool, string) ([]Account, *pagination.PaginationResult, error)
	UpdateSpeechAccount(context.Context, *Account, time.Time) (*Account, error)
}

type SpeechAccountSummary struct {
	Engine      string    `json:"engine,omitempty"`
	ID          int64     `json:"id"`
	Name        string    `json:"name"`
	Provider    string    `json:"provider"`
	Kinds       []string  `json:"kinds"`
	Status      string    `json:"status"`
	WorkspaceID string    `json:"workspace_id,omitempty"`
	Version     time.Time `json:"version"`
}

type SpeechAccountInput struct {
	Engine          string    `json:"engine,omitempty"`
	Name            string    `json:"name"`
	Provider        string    `json:"provider"`
	Kind            string    `json:"kind"`
	APIKey          string    `json:"api_key"`
	AppKey          string    `json:"app_key"`
	AccessKeyID     string    `json:"access_key_id"`
	AccessKeySecret string    `json:"access_key_secret"`
	WorkspaceID     *string   `json:"workspace_id"`
	ExpectedVersion time.Time `json:"expected_version"`
}

func speechAccountPlatform(provider, kind string) string {
	switch {
	case provider == "aliyun" && kind == "asr":
		return speechAliyunNLS
	case provider == "aliyun" && kind == "tts":
		return speechAliyunCosyVoice
	case provider == "volcengine" && (kind == "asr" || kind == "tts"):
		return speechVolcengine
	default:
		return ""
	}
}

func speechModelAccountPlatform(provider, kind, engine string) string {
	platform := speechAccountPlatform(provider, kind)
	if platform == speechAliyunNLS && engine == "dashscope" {
		return speechAliyunDashScope
	}
	return platform
}

func (s *OpenAIGatewayService) validateSpeechBindings(ctx context.Context, model, previous speech.Model, exists bool) error {
	ids := model.SupplierAccountIDs()
	accounts, err := s.accountRepo.GetByIDs(ctx, ids)
	if err != nil {
		return err
	}
	byID := make(map[int64]*Account, len(accounts))
	for _, account := range accounts {
		byID[account.ID] = account
	}
	platform := speechModelAccountPlatform(model.Provider, model.Kind, model.Engine)
	sameEngine := exists && previous.Provider == model.Provider && previous.Kind == model.Kind &&
		speechModelAccountPlatform(previous.Provider, previous.Kind, previous.Engine) == platform
	hasActive := false
	for _, id := range ids {
		account := byID[id]
		existing := sameEngine && slices.Contains(previous.SupplierAccountIDs(), id)
		if account == nil {
			if existing {
				continue
			}
			return errors.New("SPEECH_ACCOUNT_INVALID")
		}
		if !existing && (account.Platform != platform || account.Type != AccountTypeAPIKey || !account.IsActive()) {
			return errors.New("SPEECH_ACCOUNT_INVALID")
		}
		if _, err := readSpeechCredentials(account, platform); err != nil {
			if existing {
				continue
			}
			return errors.New("SPEECH_ACCOUNT_INVALID")
		}
		hasActive = hasActive || account.IsActive()
	}
	if model.Enabled && (!exists || !previous.Enabled || !sameEngine ||
		!slices.Equal(previous.SupplierAccountIDs(), ids)) && !hasActive {
		return errors.New("SPEECH_ACCOUNT_INVALID")
	}
	return nil
}

// SpeechBoundAccounts 返回编辑态所需的账号摘要。
func (s *OpenAIGatewayService) SpeechBoundAccounts(ctx context.Context, ids []int64) ([]SpeechAccountSummary, error) {
	accounts, err := s.accountRepo.GetByIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	items := make([]SpeechAccountSummary, 0, len(accounts))
	for _, account := range accounts {
		items = append(items, speechAccountSummary(account))
	}
	return items, nil
}

func speechCredentialsFor(account *Account, model speech.Model) (speech.Credentials, error) {
	if account == nil || !account.IsActive() {
		return speech.Credentials{}, ErrSpeechCredentials
	}
	return readSpeechCredentials(account, speechModelAccountPlatform(model.Provider, model.Kind, model.Engine))
}

func readSpeechCredentials(account *Account, platform string) (speech.Credentials, error) {
	if platform == "" {
		return speech.Credentials{}, ErrSpeechCredentials
	}
	switch account.Platform {
	case speechAliyunNLS, speechAliyunDashScope, speechAliyunCosyVoice, speechVolcengine:
		if account.Platform != platform {
			return speech.Credentials{}, ErrSpeechCredentials
		}
	}
	read := func(key string) string {
		value, _ := account.Credentials[key].(string)
		return strings.TrimSpace(value)
	}
	credentials := speech.Credentials{
		APIKey: read("api_key"), AppKey: read("app_key"), AccessKeyID: read("access_key_id"),
		AccessKeySecret: read("access_key_secret"), WorkspaceID: read("workspace_id"),
		MaxConcurrency: account.Concurrency,
	}
	if platform == speechAliyunNLS {
		if credentials.AppKey == "" || credentials.AccessKeyID == "" || credentials.AccessKeySecret == "" {
			return speech.Credentials{}, ErrSpeechCredentials
		}
	} else if credentials.APIKey == "" || platform == speechAliyunDashScope && !speech.ValidWorkspaceID(credentials.WorkspaceID) || platform == speechAliyunCosyVoice && credentials.WorkspaceID != "" && !speech.ValidWorkspaceID(credentials.WorkspaceID) {
		return speech.Credentials{}, ErrSpeechCredentials
	}
	return credentials, nil
}

func speechAccountSummary(account *Account) SpeechAccountSummary {
	item := SpeechAccountSummary{ID: account.ID, Name: account.Name, Status: account.Status, Version: account.UpdatedAt}
	switch account.Platform {
	case speechAliyunNLS:
		item.Engine = "nls"
		item.Provider, item.Kinds = "aliyun", []string{"asr"}
	case speechAliyunDashScope:
		item.Engine = "dashscope"
		item.Provider, item.Kinds = "aliyun", []string{"asr"}
		item.WorkspaceID, _ = account.Credentials["workspace_id"].(string)
	case speechAliyunCosyVoice:
		item.Provider, item.Kinds = "aliyun", []string{"tts"}
		item.WorkspaceID, _ = account.Credentials["workspace_id"].(string)
	case speechVolcengine:
		item.Provider, item.Kinds = "volcengine", []string{"asr", "tts"}
	}
	return item
}

func (s *OpenAIGatewayService) ListSpeechAccounts(ctx context.Context, provider, kind, search string, page int, activeOnly bool, candidateEngine ...string) ([]SpeechAccountSummary, bool, error) {
	search = strings.TrimSpace(search)
	if len(search) > 100 || page < 1 || page > 1000 {
		return nil, false, ErrSpeechCredentials
	}
	var platforms []string
	switch {
	case len(candidateEngine) > 0:
		platform := speechAccountPlatform(provider, kind)
		engine := candidateEngine[0]
		if platform == "" || engine != "" && (platform != speechAliyunNLS || engine != "dashscope" && engine != "nls") {
			return nil, false, ErrSpeechCredentials
		}
		platforms = []string{speechModelAccountPlatform(provider, kind, engine)}
	case kind != "":
		if platform := speechAccountPlatform(provider, kind); platform != "" {
			platforms = []string{platform}
			if platform == speechAliyunNLS {
				platforms = append(platforms, speechAliyunDashScope)
			}
		}
	case provider == "":
		platforms = []string{speechAliyunNLS, speechAliyunDashScope, speechAliyunCosyVoice, speechVolcengine}
	case provider == "aliyun":
		platforms = []string{speechAliyunNLS, speechAliyunDashScope, speechAliyunCosyVoice}
	case provider == "volcengine":
		platforms = []string{speechVolcengine}
	}
	if len(platforms) == 0 {
		return nil, false, ErrSpeechCredentials
	}
	repo, ok := s.accountRepo.(SpeechAccountRepository)
	if !ok {
		return nil, false, speech.ErrUnavailable
	}
	const pageSize = 50
	params := pagination.PaginationParams{Page: page, PageSize: pageSize, SortBy: "id", SortOrder: "desc"}
	rows, result, err := repo.ListSpeechAccounts(ctx, params, platforms, activeOnly || kind != "", search)
	if err != nil {
		return nil, false, err
	}
	items := make([]SpeechAccountSummary, 0, len(rows))
	for _, account := range rows {
		if len(candidateEngine) > 0 {
			if _, err := readSpeechCredentials(&account, platforms[0]); err != nil {
				continue
			}
		}
		items = append(items, speechAccountSummary(&account))
	}
	return items, page < 1000 && int64(page*pageSize) < result.Total, nil
}

// MatchSpeechAccount 按语音接入方式匹配优先级最高且凭据完整的账号。
func (s *OpenAIGatewayService) MatchSpeechAccount(ctx context.Context, provider, kind, engine string) (*SpeechAccountSummary, error) {
	platform := speechAccountPlatform(provider, kind)
	if platform == "" || engine != "" && (platform != speechAliyunNLS || engine != "nls" && engine != "dashscope") {
		return nil, ErrSpeechCredentials
	}
	if engine == "dashscope" {
		platform = speechAliyunDashScope
	}
	repo, ok := s.accountRepo.(SpeechAccountRepository)
	if !ok {
		return nil, speech.ErrUnavailable
	}
	model := speech.Model{Provider: provider, Kind: kind, Engine: engine}
	params := pagination.PaginationParams{Page: 1, PageSize: 50, SortBy: "priority", SortOrder: pagination.SortOrderAsc}
	for {
		rows, result, err := repo.ListSpeechAccounts(ctx, params, []string{platform}, true, "")
		if err != nil {
			return nil, err
		}
		for _, account := range rows {
			if _, err := speechCredentialsFor(&account, model); err == nil {
				item := speechAccountSummary(&account)
				return &item, nil
			}
		}
		if len(rows) < params.PageSize || int64(params.Offset()+len(rows)) >= result.Total {
			return nil, nil
		}
		params.Page++
	}
}

func (s *OpenAIGatewayService) SaveSpeechAccount(ctx context.Context, id int64, input SpeechAccountInput) (SpeechAccountSummary, error) {
	platform := speechAccountPlatform(input.Provider, input.Kind)
	if input.Engine != "" && (input.Provider != "aliyun" || input.Kind != "asr" || input.Engine != "nls" && input.Engine != "dashscope") {
		return SpeechAccountSummary{}, ErrSpeechCredentials
	}
	if input.Engine == "dashscope" {
		platform = speechAliyunDashScope
	}
	name := strings.TrimSpace(input.Name)
	if platform == "" || name == "" || len(name) > 100 {
		return SpeechAccountSummary{}, ErrSpeechCredentials
	}
	fields := map[string]string{"api_key": input.APIKey}
	if platform == speechAliyunNLS {
		fields = map[string]string{
			"app_key": input.AppKey, "access_key_id": input.AccessKeyID, "access_key_secret": input.AccessKeySecret,
		}
	}
	patch := make(map[string]any, len(fields)+1)
	for key, value := range fields {
		value = strings.TrimSpace(value)
		if len(value) > 1024 || strings.ContainsAny(value, "\r\n") {
			return SpeechAccountSummary{}, ErrSpeechCredentials
		}
		if value != "" {
			patch[key] = value
		}
	}
	if (platform == speechAliyunCosyVoice || platform == speechAliyunDashScope) && input.WorkspaceID != nil {
		workspace := strings.TrimSpace(*input.WorkspaceID)
		if workspace != "" && !speech.ValidWorkspaceID(workspace) {
			return SpeechAccountSummary{}, ErrSpeechCredentials
		}
		patch["workspace_id"] = workspace
	}

	if id == 0 {
		// 专用语音账号由语音目录调度，默认不进入通用模型账号池。
		account := &Account{Name: name, Platform: platform, Type: AccountTypeAPIKey, Status: StatusActive, Credentials: patch, Concurrency: 3, Priority: 50}
		if _, err := readSpeechCredentials(account, platform); err != nil {
			return SpeechAccountSummary{}, err
		}
		if err := s.accountRepo.Create(ctx, account); err != nil {
			return SpeechAccountSummary{}, err
		}
		return speechAccountSummary(account), nil
	}
	repo, ok := s.accountRepo.(SpeechAccountRepository)
	if !ok {
		return SpeechAccountSummary{}, speech.ErrUnavailable
	}
	account, err := s.accountRepo.GetByID(ctx, id)
	if err != nil {
		return SpeechAccountSummary{}, err
	}
	if account == nil || account.Platform != platform || account.Type != AccountTypeAPIKey || input.ExpectedVersion.IsZero() {
		return SpeechAccountSummary{}, ErrSpeechCredentials
	}
	if !account.UpdatedAt.Equal(input.ExpectedVersion) {
		return SpeechAccountSummary{}, ErrSpeechAccountConflict
	}
	merged := make(map[string]any, len(account.Credentials)+len(patch))
	for key, value := range account.Credentials {
		merged[key] = value
	}
	for key, value := range patch {
		merged[key] = value
	}
	update := *account
	update.Name = name
	update.Credentials = merged
	if _, err := readSpeechCredentials(&update, platform); err != nil {
		return SpeechAccountSummary{}, err
	}
	saved, err := repo.UpdateSpeechAccount(ctx, &update, input.ExpectedVersion)
	if err != nil {
		return SpeechAccountSummary{}, err
	}
	return speechAccountSummary(saved), nil
}
