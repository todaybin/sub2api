package admin

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"html"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

type managedKeyOperations interface {
	integrationKeyService
	List(context.Context, int64, pagination.PaginationParams, service.APIKeyListFilters) ([]service.APIKey, *pagination.PaginationResult, error)
	FindManagedAPIKey(context.Context, int64, int64, string) (*service.APIKey, error)
	Update(context.Context, int64, int64, service.UpdateAPIKeyRequest) (*service.APIKey, error)
	DeleteManagedAPIKey(context.Context, int64, int64, string, string) error
}

type managedKeyInput struct {
	Name      string          `json:"name"`
	ExpiresAt json.RawMessage `json:"expiresAt"`
	Version   string          `json:"version"`
}

func managedKeyView(key *service.APIKey) gin.H {
	mask := "••••••••"
	if len(key.Key) > 8 {
		mask = key.Key[:4] + mask + key.Key[len(key.Key)-4:]
	}
	status := key.Status
	if status == service.StatusActive && key.IsExpired() {
		status = service.StatusAPIKeyExpired
	}
	return gin.H{"id": strconv.FormatInt(key.ID, 10), "name": html.UnescapeString(key.Name), "maskedKey": mask,
		"createdAt": key.CreatedAt.UTC(), "expiresAt": key.ExpiresAt, "status": status, "version": service.ManagedKeyVersion(key)}
}

// ManagedAPIKeys 仅服务已签名集成，按用户和创建来源管理 API 密钥。
func (h *UserHandler) ManagedAPIKeys(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	appID := c.GetString(middleware.IntegrationAppIDContextKey)
	if appID == "" {
		response.Forbidden(c, "Signed integration required")
		return
	}
	owner, ok := integrationUserID(c)
	if !ok {
		return
	}
	keys, ok := h.integrationKeys.(managedKeyOperations)
	if !ok {
		response.ErrorFrom(c, infraerrors.ServiceUnavailable("API_KEYS_UNAVAILABLE", "key service unavailable"))
		return
	}
	if c.Request.Method == http.MethodGet {
		if rawID := c.Param("keyID"); rawID != "" {
			id, err := strconv.ParseInt(rawID, 10, 64)
			if err != nil || id <= 0 {
				response.BadRequest(c, "Invalid key ID")
				return
			}
			key, err := keys.FindManagedAPIKey(c.Request.Context(), owner, id, appID)
			if err != nil {
				response.ErrorFrom(c, err)
				return
			}
			if !key.IsActive() || key.IsExpired() || key.IsQuotaExhausted() {
				response.ErrorFrom(c, infraerrors.Conflict("API_KEY_NOT_ACTIVE", "API key is not active"))
				return
			}
			response.Success(c, gin.H{"secret": key.Key})
			return
		}
		page, size := response.ParsePagination(c)
		rows, result, err := keys.List(c.Request.Context(), owner, pagination.PaginationParams{Page: page, PageSize: min(size, 50), SortBy: "created_at", SortOrder: "desc"},
			service.APIKeyListFilters{ManagedIntegrationAppID: appID})
		if err != nil {
			response.ErrorFrom(c, err)
			return
		}
		items := make([]gin.H, 0, len(rows))
		for i := range rows {
			items = append(items, managedKeyView(&rows[i]))
		}
		response.Success(c, gin.H{"items": items, "total": result.Total, "page": page, "pageSize": min(size, 50)})
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 4096)
	var input managedKeyInput
	decoder := json.NewDecoder(c.Request.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil || decoder.Decode(new(any)) != io.EOF {
		response.BadRequest(c, "Invalid key input")
		return
	}
	input.Name = strings.TrimSpace(input.Name)
	var expiresAt *time.Time
	if len(input.ExpiresAt) != 0 {
		if err := json.Unmarshal(input.ExpiresAt, &expiresAt); err != nil {
			response.BadRequest(c, "Invalid expiry time")
			return
		}
	}
	if c.Request.Method != http.MethodDelete && (input.Name == "" || utf8.RuneCountInString(html.EscapeString(input.Name)) > 100 ||
		strings.ContainsAny(input.Name, "\r\n\x00")) {
		response.ErrorFrom(c, infraerrors.BadRequest("API_KEY_INPUT_INVALID", "Invalid key name"))
		return
	}
	keyID, _ := strconv.ParseInt(c.Param("keyID"), 10, 64)
	if _, err := hex.DecodeString(input.Version); c.Request.Method != http.MethodPost && (keyID <= 0 || len(input.Version) != 64 || err != nil) {
		response.BadRequest(c, "Invalid key ID or version")
		return
	}
	scope := "admin.users.managed-api-keys." + strings.ToLower(c.Request.Method)
	executeAdminIdempotentJSON(c, scope, struct {
		Owner, KeyID int64
		Input        managedKeyInput
	}{owner, keyID, input}, service.DefaultWriteIdempotencyTTL(), func(ctx context.Context) (any, error) {
		if expiresAt != nil && !expiresAt.After(time.Now()) {
			return nil, infraerrors.BadRequest("API_KEY_INPUT_INVALID", "Expiration must be in the future")
		}
		switch c.Request.Method {
		case http.MethodPost:
			key, err := keys.Create(ctx, owner, service.CreateAPIKeyRequest{Name: input.Name, RoutingMode: "smart", RoutingStrategy: "auto", ManagedIntegrationAppID: appID, ExactExpiresAt: expiresAt})
			if err != nil {
				return nil, err
			}
			return gin.H{"item": managedKeyView(key), "secret": key.Key}, nil
		case http.MethodPatch:
			key, err := keys.FindManagedAPIKey(ctx, owner, keyID, appID)
			if err != nil {
				return nil, err
			}
			if service.ManagedKeyVersion(key) != input.Version {
				return nil, service.ErrManagedAPIKeyConflict
			}
			key, err = keys.Update(ctx, keyID, owner, service.UpdateAPIKeyRequest{Name: &input.Name, ExpectedSettings: key,
				ExpiresAt: expiresAt, ClearExpiration: len(input.ExpiresAt) != 0 && expiresAt == nil})
			if err != nil {
				return nil, err
			}
			return gin.H{"item": managedKeyView(key)}, nil
		default:
			if err := keys.DeleteManagedAPIKey(ctx, owner, keyID, appID, input.Version); err != nil {
				return nil, err
			}
			return gin.H{"deleted": true}, nil
		}
	})
}
