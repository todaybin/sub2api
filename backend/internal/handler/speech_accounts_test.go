// Copyright (c) 2026 WorkMesh. 保留所有权利。
package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type speechCreateRepo struct {
	service.AccountRepository
	creates int
}

func (r *speechCreateRepo) Create(_ context.Context, account *service.Account) error {
	r.creates++
	account.ID = int64(r.creates)
	account.UpdatedAt = time.Now().UTC()
	return nil
}

func TestSpeechAdminAccountCreateIsIdempotent(t *testing.T) {
	gin.SetMode(gin.TestMode)
	oldCoordinator := service.DefaultIdempotencyCoordinator()
	service.SetDefaultIdempotencyCoordinator(service.NewIdempotencyCoordinator(newUserMemoryIdempotencyRepoStub(), service.DefaultIdempotencyConfig()))
	t.Cleanup(func() { service.SetDefaultIdempotencyCoordinator(oldCoordinator) })
	repo := &speechCreateRepo{}
	gateway := service.NewOpenAIGatewayService(repo, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil)
	t.Cleanup(gateway.StopOpenAICodexTicketHarvester)
	handler := &OpenAIGatewayHandler{gatewayService: gateway}
	router := gin.New()
	router.POST("/admin/speech/accounts", handler.SpeechAdminAccounts)
	send := func(body, key string, restricted bool) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/admin/speech/accounts", strings.NewReader(body))
		req.Header.Set("Idempotency-Key", key)
		if restricted {
			req = req.WithContext(adminaccess.WithPrincipal(req.Context(), &adminaccess.Principal{KeyID: "restricted"}))
		}
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec
	}
	const body = `{"name":"语音测试","provider":"volcengine","kind":"asr","api_key":"fixture-secret"}`
	require.Equal(t, http.StatusForbidden, send(body, "key", true).Code)
	require.Equal(t, http.StatusBadRequest, send(body, "", false).Code)
	require.Equal(t, http.StatusBadRequest, send(body+" {}", "key", false).Code)
	first := send(body, "key", false)
	require.Equal(t, http.StatusOK, first.Code, first.Body.String())
	require.NotContains(t, first.Body.String(), "fixture-secret")
	replay := send(body, "key", false)
	require.Equal(t, http.StatusOK, replay.Code)
	require.JSONEq(t, first.Body.String(), replay.Body.String())
	require.Equal(t, "true", replay.Header().Get("X-Idempotency-Replayed"))
	require.Equal(t, http.StatusConflict, send(strings.Replace(body, "fixture-secret", "changed", 1), "key", false).Code)
	require.Equal(t, 1, repo.creates)
}
