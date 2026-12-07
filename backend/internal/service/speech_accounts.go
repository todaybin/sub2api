// Copyright (c) 2026 WorkMesh. 保留所有权利。
package service

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
	"github.com/Wei-Shaw/sub2api/internal/service/speech"
)

const (
	speechAliyunNLS       = "speech_aliyun_nls"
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
	ID          int64     `json:"id"`
	Name        string    `json:"name"`
	Provider    string    `json:"provider"`
	Kinds       []string  `json:"kinds"`
	Status      string    `json:"status"`
	WorkspaceID string    `json:"workspace_id,omitempty"`
	Version     time.Time `json:"version"`
}

type SpeechAccountInput struct {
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

func speechCredentialsFor(account *Account, model speech.Model) (speech.Credentials, error) {
	if account == nil || !account.IsActive() {
		return speech.Credentials{}, ErrSpeechCredentials
	}
	return readSpeechCredentials(account, speechAccountPlatform(model.Provider, model.Kind))
}

func readSpeechCredentials(account *Account, platform string) (speech.Credentials, error) {
	if platform == "" {
		return speech.Credentials{}, ErrSpeechCredentials
	}
	switch account.Platform {
	case speechAliyunNLS, speechAliyunCosyVoice, speechVolcengine:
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
	} else if credentials.APIKey == "" || platform == speechAliyunCosyVoice && credentials.WorkspaceID != "" && !speech.ValidWorkspaceID(credentials.WorkspaceID) {
		return speech.Credentials{}, ErrSpeechCredentials
	}
	return credentials, nil
}

func speechAccountSummary(account *Account) SpeechAccountSummary {
	item := SpeechAccountSummary{ID: account.ID, Name: account.Name, Status: account.Status, Version: account.UpdatedAt}
	switch account.Platform {
	case speechAliyunNLS:
		item.Provider, item.Kinds = "aliyun", []string{"asr"}
	case speechAliyunCosyVoice:
		item.Provider, item.Kinds = "aliyun", []string{"tts"}
		item.WorkspaceID, _ = account.Credentials["workspace_id"].(string)
	case speechVolcengine:
		item.Provider, item.Kinds = "volcengine", []string{"asr", "tts"}
	}
	return item
}

func (s *OpenAIGatewayService) ListSpeechAccounts(ctx context.Context, provider, kind, search string, page int, activeOnly bool) ([]SpeechAccountSummary, bool, error) {
	search = strings.TrimSpace(search)
	if len(search) > 100 || page < 1 || page > 1000 {
		return nil, false, ErrSpeechCredentials
	}
	var platforms []string
	switch {
	case kind != "":
		if platform := speechAccountPlatform(provider, kind); platform != "" {
			platforms = []string{platform}
		}
	case provider == "":
		platforms = []string{speechAliyunNLS, speechAliyunCosyVoice, speechVolcengine}
	case provider == "aliyun":
		platforms = []string{speechAliyunNLS, speechAliyunCosyVoice}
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
		items = append(items, speechAccountSummary(&account))
	}
	return items, page < 1000 && int64(page*pageSize) < result.Total, nil
}

func (s *OpenAIGatewayService) SaveSpeechAccount(ctx context.Context, id int64, input SpeechAccountInput) (SpeechAccountSummary, error) {
	platform := speechAccountPlatform(input.Provider, input.Kind)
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
	if platform == speechAliyunCosyVoice && input.WorkspaceID != nil {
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
