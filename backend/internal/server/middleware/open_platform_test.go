//go:build unit

// Copyright (c) 2026 WorkMesh. 保留所有权利。
package middleware

import (
	"github.com/stretchr/testify/require"
	"net/http"
	"testing"
)

func TestOpenPlatformGatewayRoutes(t *testing.T) {
	allowed := []struct{ method, path string }{
		{http.MethodPost, "/v1/live"}, {http.MethodGet, "/v1/live/:call_id"},
		{http.MethodPost, "/backend-api/codex/realtime/calls"}, {http.MethodGet, "/backend-api/codex/:call_id"},
		{http.MethodPost, "/v1/videos"}, {http.MethodPost, "/videos/edits"},
		{http.MethodPost, "/v1/videos/extensions"}, {http.MethodGet, "/v1/videos/:request_id"},
		{http.MethodGet, "/videos/generations/:request_id/content"},
		{http.MethodPost, "/api/v3/contents/generations/tasks"},
		{http.MethodGet, "/v3/contents/generations/tasks/:task_id"},
		{http.MethodDelete, "/contents/generations/tasks/:task_id"},
		{http.MethodPost, "/v1/chat/completions"}, {http.MethodPost, "/v1beta/models/*modelAction"},
	}
	for _, test := range allowed {
		require.True(t, openPlatformGatewayRoute(test.method, test.path), test.method+" "+test.path)
	}
	denied := []struct{ method, path string }{
		{http.MethodDelete, "/v1/videos/:request_id"},
		{http.MethodPost, "/v1/videos/unknown"},
		{http.MethodPut, "/api/v3/contents/generations/tasks"},
		{http.MethodGet, "/v1/admin/settings"},
	}
	for _, test := range denied {
		require.False(t, openPlatformGatewayRoute(test.method, test.path), test.method+" "+test.path)
	}
}
