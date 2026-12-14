// Copyright (c) 2026 WorkMesh. 保留所有权利。
package handler

import (
	"context"
	"errors"
	"github.com/Wei-Shaw/sub2api/internal/service/speech"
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

func TestSpeechSynthesisDurationUsesOutputSamples(t *testing.T) {
	price := 10.0
	model := speech.Model{Kind: "tts", PointsPerMinute: &price}
	if got := speechSynthesisEstimate(model, 2000); got != 60 {
		t.Fatalf("duration preauthorization: %v", got)
	}
	for _, tc := range []struct {
		bytes int64
		want  float64
	}{
		{0, 0}, {16, 0.0005}, {96000, 3}, {224000, 7},
	} {
		got, err := speechSynthesisUsage(model, tc.bytes, 999, nil)
		if err != nil || got != tc.want {
			t.Errorf("bytes=%d: got %v, want %v, err=%v", tc.bytes, got, tc.want, err)
		}
	}
	if _, err := speechSynthesisUsage(model, 3, 999, nil); err == nil {
		t.Fatal("accepted incomplete PCM sample")
	}
	model.PointsPerMinute = nil
	if got, err := speechSynthesisUsage(model, 96000, 999, nil); err != nil || got != 999 {
		t.Fatalf("legacy character pricing: got %v, err=%v", got, err)
	}
}
