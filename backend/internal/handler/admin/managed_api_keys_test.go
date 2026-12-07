//go:build unit

package admin

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type managedCredentialOperationsStub struct {
	integrationKeyStub
	key *service.APIKey
}

func (s *managedCredentialOperationsStub) List(context.Context, int64, pagination.PaginationParams, service.APIKeyListFilters) ([]service.APIKey, *pagination.PaginationResult, error) {
	return nil, &pagination.PaginationResult{}, nil
}

func (s *managedCredentialOperationsStub) FindManagedAPIKey(_ context.Context, ownerID, keyID int64, appID string) (*service.APIKey, error) {
	if ownerID != 7 || keyID != 42 || appID != "test-app" || s.key == nil || s.key.UserID != ownerID || s.key.ID != keyID || s.key.ManagedIntegrationAppID != appID {
		return nil, service.ErrAPIKeyNotFound
	}
	return s.key, nil
}

func (s *managedCredentialOperationsStub) Update(context.Context, int64, int64, service.UpdateAPIKeyRequest) (*service.APIKey, error) {
	return s.key, nil
}

func (s *managedCredentialOperationsStub) DeleteManagedAPIKey(context.Context, int64, int64, string, string) error {
	return nil
}

func managedCredentialRouter(keys *managedCredentialOperationsStub, integration bool) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	if integration {
		r.Use(markIntegration)
	}
	h := &UserHandler{adminService: newStubAdminService(), integrationKeys: keys}
	r.GET("/users/:id/managed-api-keys/:keyID/credential", h.ManagedAPIKeys)
	return r
}

func managedCredentialRequest(r *gin.Engine, userID, keyID string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/users/"+userID+"/managed-api-keys/"+keyID+"/credential", nil)
	r.ServeHTTP(rec, req)
	return rec
}

func TestManagedAPIKeyCredentialRequiresOwnedActiveIntegrationKey(t *testing.T) {
	keys := &managedCredentialOperationsStub{key: &service.APIKey{
		ID: 42, UserID: 7, ManagedIntegrationAppID: "test-app", Key: "sk-managed-credential",
		Status: service.StatusAPIKeyActive,
	}}
	r := managedCredentialRouter(keys, true)
	rec := managedCredentialRequest(r, "7", "42")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Equal(t, "no-store", rec.Header().Get("Cache-Control"))
	require.Contains(t, rec.Body.String(), `"secret":"sk-managed-credential"`)

	otherOwner := managedCredentialRequest(r, "8", "42")
	require.Equal(t, http.StatusNotFound, otherOwner.Code)
	require.NotContains(t, otherOwner.Body.String(), keys.key.Key)

	keys.key.ExpiresAt = func() *time.Time { value := time.Now().Add(-time.Minute); return &value }()
	expired := managedCredentialRequest(r, "7", "42")
	require.Equal(t, http.StatusConflict, expired.Code)
	require.NotContains(t, expired.Body.String(), keys.key.Key)

	keys.key.ExpiresAt = nil
	keys.key.Status = service.StatusAPIKeyDisabled
	disabled := managedCredentialRequest(r, "7", "42")
	require.Equal(t, http.StatusConflict, disabled.Code)
	require.NotContains(t, disabled.Body.String(), keys.key.Key)

	keys.key.Status = service.StatusAPIKeyActive
	keys.key.Quota, keys.key.QuotaUsed = 1, 1
	exhausted := managedCredentialRequest(r, "7", "42")
	require.Equal(t, http.StatusConflict, exhausted.Code)
	require.NotContains(t, exhausted.Body.String(), keys.key.Key)

	unsigned := managedCredentialRouter(keys, false)
	forbidden := managedCredentialRequest(unsigned, strconv.Itoa(7), strconv.Itoa(42))
	require.Equal(t, http.StatusForbidden, forbidden.Code)
	require.NotContains(t, forbidden.Body.String(), keys.key.Key)
}
