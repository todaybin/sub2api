package middleware

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"

	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
)

const (
	IntegrationAuthenticatedContextKey = "integration_admin_authenticated"
	IntegrationAppIDContextKey         = "integration_admin_appid"
	integrationTimestampTolerance      = 5 * time.Minute
	integrationNonceTTL                = 5 * time.Minute
)

type integrationRequestContextKey struct{}

type integrationRequestIdentity struct {
	AppID     string
	Admin     AuthSubject
	AdminRole string
}

// NewIntegrationAdminGateway authenticates a signed request and then dispatches
// it to the corresponding existing /api/v1/admin route. No business handler is
// duplicated for third-party callers.
func NewIntegrationAdminGateway(engine *gin.Engine, settings *service.SettingService, users *service.UserService, redisClient *redis.Client) gin.HandlerFunc {
	return func(c *gin.Context) {
		path := c.Param("path")
		if path == "" || path == "/" || strings.Contains(path, "..") || strings.Contains(path, "\\") {
			AbortWithError(c, http.StatusNotFound, "INTEGRATION_ROUTE_NOT_FOUND", "Integration route not found")
			return
		}
		targetPath := "/api/v1/admin" + path
		if integrationRouteForbidden(path) {
			AbortWithError(c, http.StatusForbidden, "INTEGRATION_ROUTE_FORBIDDEN", "This admin route is not available to integrations")
			return
		}
		// 在读取签名正文前限制新写入端点的请求大小。
		if path == "/open-platform/portal-applications" || strings.HasPrefix(path, "/subscriptions/control-v1/") ||
			strings.HasPrefix(path, "/users/") && (strings.Contains(path, "/managed-api-keys") || strings.HasSuffix(path, "/workmesh-smart-routing")) {
			c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 4096)
		}
		appid, ok := verifyIntegrationRequest(c, targetPath, settings, redisClient)
		if !ok {
			return
		}
		admin, err := users.GetFirstAdmin(c.Request.Context())
		if err != nil {
			AbortWithError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "No admin user found")
			return
		}

		// HandleContext resets Gin keys, so carry the verified identity in the
		// request context. adminAuth restores it for the reused admin route.
		c.Request = c.Request.WithContext(context.WithValue(c.Request.Context(), integrationRequestContextKey{}, integrationRequestIdentity{
			AppID:     appid,
			Admin:     AuthSubject{UserID: admin.ID, Concurrency: admin.Concurrency},
			AdminRole: admin.Role,
		}))

		originalPath, originalRawPath := c.Request.URL.Path, c.Request.URL.RawPath
		c.Request.URL.Path = targetPath
		c.Request.URL.RawPath = ""
		engine.HandleContext(c)
		c.Request.URL.Path, c.Request.URL.RawPath = originalPath, originalRawPath
		// HandleContext restores the outer handler index but leaves the target
		// handler chain installed. Stop the outer chain to avoid executing the
		// admin business handler a second time after the path is restored.
		c.Abort()
	}
}

func integrationIdentityFromRequest(ctx context.Context) (integrationRequestIdentity, bool) {
	identity, ok := ctx.Value(integrationRequestContextKey{}).(integrationRequestIdentity)
	return identity, ok && identity.AppID != "" && identity.Admin.UserID > 0
}

func verifyIntegrationRequest(c *gin.Context, targetPath string, settings *service.SettingService, redisClient *redis.Client) (string, bool) {
	apiKey := c.GetHeader("x-api-key")
	appid := strings.TrimSpace(c.GetHeader("X-App-Id"))
	timestampRaw := strings.TrimSpace(c.GetHeader("X-Timestamp"))
	nonce := strings.TrimSpace(c.GetHeader("X-Nonce"))
	signature := strings.ToLower(strings.TrimSpace(c.GetHeader("X-Signature")))
	if apiKey == "" || appid == "" || timestampRaw == "" || nonce == "" || signature == "" || c.GetHeader("X-Integration-ID") != "" {
		AbortWithError(c, http.StatusUnauthorized, "INTEGRATION_AUTH_FAILED", "Integration authentication headers are required")
		return "", false
	}
	if len(nonce) > 128 || len(signature) != sha256.Size*2 {
		AbortWithError(c, http.StatusUnauthorized, "INTEGRATION_AUTH_FAILED", "Invalid integration authentication")
		return "", false
	}
	timestamp, err := strconv.ParseInt(timestampRaw, 10, 64)
	if err != nil || time.Since(time.Unix(timestamp, 0)).Abs() > integrationTimestampTolerance {
		AbortWithError(c, http.StatusUnauthorized, "INTEGRATION_TIMESTAMP_EXPIRED", "Integration timestamp is outside the allowed window")
		return "", false
	}
	storedKey, err := settings.GetAdminAPIKey(c.Request.Context())
	if err != nil {
		AbortWithError(c, http.StatusServiceUnavailable, "INTEGRATION_AUTH_UNAVAILABLE", "Integration authentication is unavailable")
		return "", false
	}
	if storedKey == "" || subtle.ConstantTimeCompare([]byte(apiKey), []byte(storedKey)) != 1 {
		AbortWithError(c, http.StatusUnauthorized, "INTEGRATION_AUTH_FAILED", "Invalid integration authentication")
		return "", false
	}
	credentials, err := settings.GetIntegrationAdminCredentials(c.Request.Context())
	if err != nil {
		AbortWithError(c, http.StatusServiceUnavailable, "INTEGRATION_AUTH_UNAVAILABLE", "Integration authentication is unavailable")
		return "", false
	}
	if credentials == nil || !credentials.Enabled || subtle.ConstantTimeCompare([]byte(appid), []byte(credentials.AppID)) != 1 {
		AbortWithError(c, http.StatusUnauthorized, "INTEGRATION_AUTH_FAILED", "Invalid integration authentication")
		return "", false
	}
	body, err := io.ReadAll(c.Request.Body)
	if err != nil {
		AbortWithError(c, http.StatusBadRequest, "INVALID_REQUEST_BODY", "Unable to read request body")
		return "", false
	}
	c.Request.Body = io.NopCloser(bytes.NewReader(body))
	canonical := IntegrationCanonicalString(c.Request.Method, targetPath, appid, timestampRaw, nonce, body)
	mac := hmac.New(sha256.New, []byte(credentials.Secret))
	_, _ = mac.Write([]byte(canonical))
	expected := hex.EncodeToString(mac.Sum(nil))
	if subtle.ConstantTimeCompare([]byte(expected), []byte(signature)) != 1 {
		AbortWithError(c, http.StatusUnauthorized, "INTEGRATION_SIGNATURE_INVALID", "Invalid integration signature")
		return "", false
	}
	if redisClient == nil {
		AbortWithError(c, http.StatusServiceUnavailable, "INTEGRATION_NONCE_STORE_UNAVAILABLE", "Integration replay protection is unavailable")
		return "", false
	}
	nonceHash := sha256.Sum256([]byte(appid + "\n" + nonce))
	accepted, err := redisClient.SetNX(c.Request.Context(), "integration:admin:nonce:"+hex.EncodeToString(nonceHash[:]), "1", integrationNonceTTL).Result()
	if err != nil {
		AbortWithError(c, http.StatusServiceUnavailable, "INTEGRATION_NONCE_STORE_UNAVAILABLE", "Integration replay protection is unavailable")
		return "", false
	}
	if !accepted {
		AbortWithError(c, http.StatusConflict, "INTEGRATION_NONCE_REPLAYED", "Integration nonce has already been used")
		return "", false
	}
	return appid, true
}

func integrationRouteForbidden(path string) bool {
	forbiddenPrefixes := []string{
		"/settings/admin-api-key", "/settings/integration-admin", "/backups", "/system", "/audit-logs/clear",
	}
	for _, prefix := range forbiddenPrefixes {
		if path == prefix || strings.HasPrefix(path, prefix+"/") {
			return true
		}
	}
	return false
}

func IntegrationCanonicalString(method, targetPath, appid, timestamp, nonce string, body []byte) string {
	hash := sha256.Sum256(body)
	return fmt.Sprintf("%s\n%s\n%s\n%s\n%s\n%s", method, targetPath, appid, timestamp, nonce, hex.EncodeToString(hash[:]))
}
