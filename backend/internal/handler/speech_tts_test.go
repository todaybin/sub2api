// Copyright (c) 2026 WorkMesh. 保留所有权利。
package handler

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

func TestSpeechSmartKeyUsesSpeechRoutes(t *testing.T) {
	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Set(string(middleware.ContextKeyAPIKey), &service.APIKey{RoutingMode: "smart"})
	})
	router.Use((&GatewayHandler{}).SmartRouting(nil))
	router.GET("/v1/speech/catalog", func(c *gin.Context) { c.Status(http.StatusNoContent) })
	router.POST("/v1/speech/sessions", func(c *gin.Context) { c.Status(http.StatusNoContent) })
	router.GET("/v1/speech/sessions/:id/usage", func(c *gin.Context) { c.Status(http.StatusNoContent) })
	router.POST("/v1/responses", func(c *gin.Context) { c.Status(http.StatusNoContent) })
	for _, tc := range []struct {
		method, path string
		want         int
	}{
		{http.MethodGet, "/v1/speech/catalog", http.StatusNoContent},
		{http.MethodPost, "/v1/speech/sessions", http.StatusNoContent},
		{http.MethodGet, "/v1/speech/sessions/id/usage", http.StatusNoContent},
		{http.MethodPost, "/v1/responses", http.StatusBadRequest},
	} {
		response := httptest.NewRecorder()
		router.ServeHTTP(response, httptest.NewRequest(tc.method, tc.path, nil))
		if response.Code != tc.want {
			t.Errorf("%s %s 返回 %d，期望 %d", tc.method, tc.path, response.Code, tc.want)
		}
	}
}

func TestSpeechSynthesisDisconnectStillCollectsProviderUsage(t *testing.T) {
	for _, cancelFirst := range []bool{false, true} {
		ctx, cancel := context.WithCancel(context.Background())
		sends := 0
		sink := speechSynthesisSink(ctx, func([]byte) error { sends++; return errors.New("client disconnected") })
		if cancelFirst {
			cancel()
		}
		for i := 0; i < 3; i++ {
			if err := sink([]byte{1, 2}); err != nil {
				t.Fatal("客户端取消不应中断上游计量", err)
			}
		}
		cancel()
		want := 1
		if cancelFirst {
			want = 0
		}
		if sends != want {
			t.Fatalf("断连后重复写音频: %d", sends)
		}
	}
}
