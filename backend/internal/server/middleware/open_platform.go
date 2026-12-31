// Copyright (c) 2026 WorkMesh. 保留所有权利。
package middleware

import (
	"net/http"
	"regexp"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/config"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

var invocationID = regexp.MustCompile("^[a-zA-Z0-9_-]{1,64}$")

const openPlatformRouteKey = "open_platform_route_key"

func openPlatformRoutingKey(c *gin.Context) (int64, bool) {
	value, _ := c.Get(openPlatformRouteKey)
	id, ok := value.(int64)
	return id, ok
}

func WithOpenPlatformGateway(base APIKeyAuthMiddleware, platform *service.OpenPlatform, keys *service.APIKeyService, subscriptions *service.SubscriptionService, cfg *config.Config) APIKeyAuthMiddleware {
	if platform == nil {
		return base
	}
	next := apiKeyAuthWithSubscription(keys, subscriptions, cfg)
	return func(c *gin.Context) {
		secret := extractAPIKeyForGoogle(c)
		delegated := service.IsWalletAccess(secret)
		if !service.IsOpenPlatformKey(secret) && !delegated {
			gin.HandlerFunc(base)(c)
			return
		}
		if cfg.RunMode == config.RunModeSimple || !openPlatformGatewayRoute(c.Request.Method, c.FullPath()) {
			AbortWithError(c, http.StatusForbidden, "OPEN_PLATFORM_ROUTE_UNAVAILABLE", "应用密钥未开通该模型接口")
			return
		}
		if len(c.Request.Header.Values("X-External-User-Id")) > 1 || len(c.Request.Header.Values("X-External-User-Id-Encoding")) > 1 {
			AbortWithError(c, http.StatusBadRequest, "OPEN_PLATFORM_INVALID", "只能指定一个调用标识")
			return
		}
		external, err := service.OpenPlatformExternalID(c.GetHeader("X-External-User-Id"), c.GetHeader("X-External-User-Id-Encoding"))
		if err != nil {
			AbortWithError(c, http.StatusBadRequest, "OPEN_PLATFORM_INVALID", "调用标识格式无效")
			return
		}
		var keyID int64
		var scope service.OpenPlatformBillingScope
		reference := c.GetHeader("X-External-Request-Id")
		route := c.GetHeader("X-Open-Platform-Account")
		if len(c.Request.Header.Values("X-External-Request-Id")) > 1 || len(c.Request.Header.Values("X-Open-Platform-Account")) > 1 || (reference != "" && !invocationID.MatchString(reference)) || (route != "" && route != "external") {
			AbortWithError(c, http.StatusBadRequest, "OPEN_PLATFORM_INVALID", "请求标识或账号类型无效")
			return
		}
		if route == "external" || delegated {
			catalog := c.Request.Method == http.MethodGet && c.FullPath() == "/v1/models"
			if !catalog && !(c.Request.Method == http.MethodPost && (c.FullPath() == "/v1/chat/completions" || c.FullPath() == "/v1/responses")) {
				AbortWithError(c, http.StatusForbidden, "OPEN_PLATFORM_ROUTE_UNAVAILABLE", "账号不支持该接口")
				return
			}
			if delegated {
				if route != "" || external != "" || c.GetHeader("Authorization") != "Bearer "+secret {
					AbortWithError(c, http.StatusForbidden, "OPEN_PLATFORM_INVALID", "不能更改授权钱包")
					return
				}
				keyID, scope, err = platform.WalletAccess(c.Request.Context(), secret, "inference")
			} else {
				keyID, scope, err = platform.AccountInferenceIdentity(c.Request.Context(), secret, external, catalog)
			}
		} else {
			keyID, scope, err = platform.InferenceIdentity(c.Request.Context(), secret, external)
		}
		scope.ExternalRequestID = reference
		c.Request.Header.Del("X-External-Request-Id")
		c.Request.Header.Del("X-Open-Platform-Account")
		if err != nil {
			AbortWithError(c, infraerrors.Code(err), infraerrors.Reason(err), infraerrors.Message(err))
			return
		}
		if scope.AppKeyID > 0 && c.Request.Method == http.MethodPost {
			defer keys.TrackApplicationSlot(c.Request.Context(), scope.AppKeyID)()
		}
		c.Set(openPlatformRouteKey, keyID)
		c.Request.Header.Set("Authorization", "Bearer "+secret)
		c.Request.Header.Del("X-Api-Key")
		c.Request.Header.Del("X-Goog-Api-Key")
		query := c.Request.URL.Query()
		query.Del("key")
		c.Request.URL.RawQuery = query.Encode()
		c.Request.Header.Del("X-External-User-Id")
		c.Request.Header.Del("X-External-User-Id-Encoding")
		c.Request = c.Request.WithContext(service.WithOpenPlatformBilling(c.Request.Context(), scope))
		if allowGoogleQueryKey(c.Request.URL.Path) {
			APIKeyAuthWithSubscriptionGoogle(keys, subscriptions, cfg)(c)
		} else {
			next(c)
		}
	}
}

func openPlatformGatewayRoute(method, path string) bool {
	path = strings.TrimPrefix(path, "/antigravity")
	switch path {
	case "/v1/live", "/backend-api/codex/realtime/calls":
		return method == http.MethodPost
	case "/v1/live/:call_id", "/backend-api/codex/:call_id":
		return method == http.MethodGet
	}
	path = strings.TrimPrefix(path, "/backend-api/codex")
	switch path {
	case "/v1beta/cachedContents":
		return method == http.MethodGet || method == http.MethodPost
	case "/v1beta/cachedContents/:cacheID":
		return method == http.MethodGet || method == http.MethodPatch || method == http.MethodDelete
	}
	if strings.HasPrefix(path, "/v1beta/models") {
		return method == http.MethodGet || method == http.MethodPost
	}
	if strings.HasPrefix(path, "/v1/images/batches") {
		return method == http.MethodGet || method == http.MethodPost || method == http.MethodDelete
	}

	for _, prefix := range []string{"/api/v3", "/v3", "/v1", ""} {
		base := prefix + "/contents/generations/tasks"
		if path == base {
			return method == http.MethodPost
		}
		if path == base+"/:task_id" {
			return method == http.MethodGet || method == http.MethodDelete
		}
	}
	videoPath := strings.TrimPrefix(path, "/v1")
	switch videoPath {
	case "/videos", "/videos/generations", "/videos/edits", "/videos/extensions":
		return method == http.MethodPost
	case "/videos/:request_id", "/videos/:request_id/content",
		"/videos/generations/:request_id", "/videos/generations/:request_id/content",
		"/videos/edits/:request_id", "/videos/edits/:request_id/content",
		"/videos/extensions/:request_id", "/videos/extensions/:request_id/content":
		return method == http.MethodGet
	}
	switch method {
	case http.MethodGet:
		if path == "/v1/responses" || path == "/responses" {
			return true
		}
		return path == "/v1/models" || path == "/v1/models/:model" || path == "/models" || path == "/models/:model" || path == "/v1/speech/catalog" || path == "/v1/speech/sessions/:id/usage" || path == "/v1/images/tasks/:task_id" || path == "/images/tasks/:task_id"
	case http.MethodPost:
		switch path {
		case "/v1/speech/sessions", "/v1/chat/completions", "/chat/completions", "/v1/responses", "/responses", "/v1/messages",
			"/v1/embeddings", "/embeddings", "/v1/systemone", "/v1/alpha/search", "/alpha/search",
			"/v1/web_search", "/web_search", "/v1/x_search", "/x_search", "/v1/images/generations", "/images/generations",
			"/v1/images/edits", "/images/edits", "/v1/images/generations/async", "/images/generations/async", "/v1/images/edits/async", "/images/edits/async", "/v1/messages/count_tokens", "/messages", "/messages/count_tokens", "/v1/responses/*subpath", "/responses/*subpath":
			return true
		}
	}
	return false
}
