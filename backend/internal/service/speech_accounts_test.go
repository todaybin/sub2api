// Copyright (c) 2026 WorkMesh. 保留所有权利。
package service

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
	"github.com/Wei-Shaw/sub2api/internal/service/speech"
	"github.com/stretchr/testify/require"
)

type speechAccountRepoStub struct {
	AccountRepository
	account   Account
	platforms []string
	active    bool
	race      bool
	batch     []*Account
	list      func(pagination.PaginationParams) ([]Account, *pagination.PaginationResult, error)
}

func (r *speechAccountRepoStub) Create(_ context.Context, account *Account) error {
	account.ID = 7
	account.UpdatedAt = time.Now().UTC()
	r.account = *account
	return nil
}

func (r *speechAccountRepoStub) GetByID(context.Context, int64) (*Account, error) {
	return &r.account, nil
}

func (r *speechAccountRepoStub) GetByIDs(context.Context, []int64) ([]*Account, error) {
	return r.batch, nil
}

func (r *speechAccountRepoStub) ListSpeechAccounts(_ context.Context, params pagination.PaginationParams, platforms []string, active bool, _ string) ([]Account, *pagination.PaginationResult, error) {
	r.platforms = platforms
	r.active = active
	if r.list != nil {
		return r.list(params)
	}
	return []Account{r.account}, &pagination.PaginationResult{Total: int64(params.PageSize) + 1}, nil
}

func (r *speechAccountRepoStub) UpdateSpeechAccount(_ context.Context, account *Account, expected time.Time) (*Account, error) {
	if r.race || !r.account.UpdatedAt.Equal(expected) {
		return nil, ErrSpeechAccountConflict
	}
	r.account = *account
	r.account.UpdatedAt = expected.Add(time.Second)
	return &r.account, nil
}

func TestSpeechSupplierOrderSkipsUnavailableAccounts(t *testing.T) {
	supplier := func(id int64, status, platform string) *Account {
		return &Account{ID: id, Platform: platform, Status: status,
			Credentials: map[string]any{"api_key": "fixture", "workspace_id": "fixture-workspace"}}
	}
	repo := &speechAccountRepoStub{batch: []*Account{
		supplier(4, StatusActive, speechAliyunDashScope),
		supplier(2, StatusActive, speechAliyunNLS),
		supplier(3, StatusActive, speechAliyunDashScope),
		supplier(1, "inactive", speechAliyunDashScope),
	}}
	gateway := &OpenAIGatewayService{accountRepo: repo}
	model := speech.Model{Provider: "aliyun", Kind: "asr", Engine: "dashscope", AccountID: 1, AccountIDs: []int64{1, 2, 3, 4}}
	_, suppliers, err := gateway.SpeechSuppliers(context.Background(), model)
	require.NoError(t, err)
	require.Len(t, suppliers, 2)
	require.Equal(t, int64(3), suppliers[0].ID)
	require.Equal(t, int64(4), suppliers[1].ID)
}

func TestSpeechAccountCredentialsAndFiltering(t *testing.T) {
	ctx := context.Background()
	repo := &speechAccountRepoStub{}
	gateway := &OpenAIGatewayService{accountRepo: repo}
	input := SpeechAccountInput{Name: "语音账号", Provider: "aliyun", Kind: "asr", APIKey: "wrong-provider-key"}
	_, err := gateway.SaveSpeechAccount(ctx, 0, input)
	require.ErrorIs(t, err, ErrSpeechCredentials)
	input.AppKey, input.AccessKeyID, input.AccessKeySecret = "fixture-app", "fixture-id", "fixture-secret"
	item, err := gateway.SaveSpeechAccount(ctx, 0, input)
	require.NoError(t, err)
	require.Equal(t, []string{"asr"}, item.Kinds)
	require.False(t, repo.account.Schedulable)
	require.NotContains(t, repo.account.Credentials, "api_key")

	rows, more, err := gateway.ListSpeechAccounts(ctx, "", "", "", 1, false)
	require.NoError(t, err)
	require.True(t, more)
	require.Len(t, rows, 1)
	require.Equal(t, []string{speechAliyunNLS, speechAliyunDashScope, speechAliyunCosyVoice, speechVolcengine}, repo.platforms)
	require.False(t, repo.active)
	body, err := json.Marshal(rows)
	require.NoError(t, err)
	for _, value := range []string{input.AppKey, input.AccessKeyID, input.AccessKeySecret} {
		require.NotContains(t, string(body), value)
	}
	_, _, err = gateway.ListSpeechAccounts(ctx, "aliyun", "asr", "", 1, false)
	require.NoError(t, err)
	require.Equal(t, []string{speechAliyunNLS, speechAliyunDashScope}, repo.platforms)
	require.True(t, repo.active)
	_, err = speechCredentialsFor(&repo.account, speech.Model{Provider: "aliyun", Kind: "tts"})
	require.ErrorIs(t, err, ErrSpeechCredentials)
	legacy := &Account{Platform: "openai", Status: StatusActive, Credentials: map[string]any{"api_key": "fixture"}}
	for _, kind := range []string{"asr", "tts"} {
		_, err = speechCredentialsFor(legacy, speech.Model{Provider: "volcengine", Kind: kind})
		require.NoError(t, err)
	}
}

func TestSpeechAccountEditPreservesCredentialsAndRejectsConcurrentWrites(t *testing.T) {
	ctx := context.Background()
	repo := &speechAccountRepoStub{}
	gateway := &OpenAIGatewayService{accountRepo: repo}
	workspace := "fixture-workspace"
	input := SpeechAccountInput{Name: "原名称", Provider: "aliyun", Kind: "tts", APIKey: "fixture-key", WorkspaceID: &workspace}
	item, err := gateway.SaveSpeechAccount(ctx, 0, input)
	require.NoError(t, err)
	require.Equal(t, workspace, item.WorkspaceID)
	empty := ""
	edit := SpeechAccountInput{Name: "新名称", Provider: "aliyun", Kind: "tts", ExpectedVersion: item.Version, WorkspaceID: &empty}
	updated, err := gateway.SaveSpeechAccount(ctx, item.ID, edit)
	require.NoError(t, err)
	require.Empty(t, updated.WorkspaceID)
	require.Equal(t, "fixture-key", repo.account.Credentials["api_key"])
	_, err = gateway.SaveSpeechAccount(ctx, item.ID, edit)
	require.ErrorIs(t, err, ErrSpeechAccountConflict)
	edit.ExpectedVersion, repo.race = updated.Version, true
	edit.APIKey = "concurrent-key"
	_, err = gateway.SaveSpeechAccount(ctx, item.ID, edit)
	require.ErrorIs(t, err, ErrSpeechAccountConflict)
	require.Equal(t, "fixture-key", repo.account.Credentials["api_key"])
}

func TestSpeechDashScopeAccountSeparatesNLSAndRequiresWorkspace(t *testing.T) {
	repo := &speechAccountRepoStub{}
	gateway := &OpenAIGatewayService{accountRepo: repo}
	input := SpeechAccountInput{Name: "百炼识别", Provider: "aliyun", Kind: "asr", Engine: "dashscope", APIKey: "fixture-key"}
	_, err := gateway.SaveSpeechAccount(context.Background(), 0, input)
	require.ErrorIs(t, err, ErrSpeechCredentials)
	workspace := "fixture-workspace"
	input.WorkspaceID = &workspace
	summary, err := gateway.SaveSpeechAccount(context.Background(), 0, input)
	require.NoError(t, err)
	require.Equal(t, "dashscope", summary.Engine)
	require.Equal(t, speechAliyunDashScope, repo.account.Platform)
	_, err = speechCredentialsFor(&repo.account, speech.Model{Provider: "aliyun", Kind: "asr"})
	require.ErrorIs(t, err, ErrSpeechCredentials)
	_, err = speechCredentialsFor(&repo.account, speech.Model{Provider: "aliyun", Kind: "asr", Engine: "dashscope"})
	require.NoError(t, err)
}

func TestMatchSpeechAccountSkipsInvalidCredentialsAcrossPages(t *testing.T) {
	ctx := context.Background()
	repo := &speechAccountRepoStub{}
	gateway := &OpenAIGatewayService{accountRepo: repo}
	pages := 0
	repo.list = func(params pagination.PaginationParams) ([]Account, *pagination.PaginationResult, error) {
		pages++
		require.Equal(t, pages, params.Page)
		require.Equal(t, "priority", params.SortBy)
		require.Equal(t, pagination.SortOrderAsc, params.SortOrder)
		require.Equal(t, []string{speechAliyunDashScope}, repo.platforms)
		require.True(t, repo.active)
		result := &pagination.PaginationResult{Total: int64(params.PageSize) + 2}
		if params.Page == 1 {
			return make([]Account, params.PageSize), result, nil
		}
		valid := Account{ID: 7, Name: "百炼识别", Type: AccountTypeAPIKey, Platform: speechAliyunDashScope, Status: StatusActive,
			Credentials: map[string]any{"api_key": "fixture-key", "workspace_id": "fixture-workspace"}}
		next := valid
		next.ID = 8
		return []Account{valid, next}, result, nil
	}
	item, err := gateway.MatchSpeechAccount(ctx, "aliyun", "asr", "dashscope")
	require.NoError(t, err)
	require.NotNil(t, item)
	require.Equal(t, int64(7), item.ID)
	require.Equal(t, 2, pages)

	repo.list = func(params pagination.PaginationParams) ([]Account, *pagination.PaginationResult, error) {
		require.Equal(t, []string{speechAliyunNLS}, repo.platforms)
		return nil, &pagination.PaginationResult{}, nil
	}
	item, err = gateway.MatchSpeechAccount(ctx, "aliyun", "asr", "nls")
	require.NoError(t, err)
	require.Nil(t, item)
	_, err = gateway.MatchSpeechAccount(ctx, "volcengine", "asr", "dashscope")
	require.ErrorIs(t, err, ErrSpeechCredentials)
}

// speechDefaultSettingsRepo 只保存本测试的目录配置。
type speechDefaultSettingsRepo struct {
	SettingRepository
	raw string
}

func (r *speechDefaultSettingsRepo) Set(_ context.Context, key, value string) error {
	r.raw = value
	return nil
}
func TestSpeechDefaultsAreUniquePerCapability(t *testing.T) {
	price := 1000.0
	model := speech.Model{ID: "qwen", Label: "Qwen", Provider: "aliyun", Kind: "asr", Engine: "dashscope", Region: "cn-beijing", UpstreamModel: "qwen-audio-3.1-asr-flash-streaming", Languages: []string{"auto"}, AccountID: 1, Groups: []int64{16}, PointsPerMinute: &price, Unit: "seconds", Version: "v1", Enabled: true, Default: true}
	repo := &speechDefaultSettingsRepo{}
	settings := &SettingService{settingRepo: repo}
	second := model
	second.ID = "fun"
	second.UpstreamModel = "fun-asr-realtime"
	require.EqualError(t, settings.SetSpeechModels(context.Background(), []speech.Model{model, second}), "SPEECH_DEFAULT_INVALID")
	require.Empty(t, repo.raw)
	second.Mode = "single"
	require.NoError(t, settings.SetSpeechModels(context.Background(), []speech.Model{model, second}))
	require.NotEmpty(t, repo.raw)
}
