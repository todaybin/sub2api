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

func (r *speechAccountRepoStub) ListSpeechAccounts(_ context.Context, params pagination.PaginationParams, platforms []string, active bool, _ string) ([]Account, *pagination.PaginationResult, error) {
	r.platforms = platforms
	r.active = active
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
	require.Equal(t, []string{speechAliyunNLS, speechAliyunCosyVoice, speechVolcengine}, repo.platforms)
	require.False(t, repo.active)
	body, err := json.Marshal(rows)
	require.NoError(t, err)
	for _, value := range []string{input.AppKey, input.AccessKeyID, input.AccessKeySecret} {
		require.NotContains(t, string(body), value)
	}
	_, _, err = gateway.ListSpeechAccounts(ctx, "aliyun", "asr", "", 1, false)
	require.NoError(t, err)
	require.Equal(t, []string{speechAliyunNLS}, repo.platforms)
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
