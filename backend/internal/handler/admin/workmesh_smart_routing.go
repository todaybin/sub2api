package admin

import (
	"context"
	"encoding/json"
	"io"
	"net/http"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/gin-gonic/gin"
)

type workMeshSmartRoutingBinder interface {
	BindWorkMeshSmartRouting(ctx context.Context, userID, keyID int64, appID, externalID, fingerprint string) error
}

// BindWorkMeshSmartRouting 校验签名并登记当前集成的默认 Key 归属。
func (h *UserHandler) BindWorkMeshSmartRouting(c *gin.Context) {
	appID := c.GetString(middleware.IntegrationAppIDContextKey)
	if !isIntegrationRequest(c) || appID == "" {
		response.Forbidden(c, "Signed integration required")
		return
	}
	owner, ok := integrationUserID(c)
	if !ok {
		return
	}
	binder, ok := h.integrationKeys.(workMeshSmartRoutingBinder)
	if !ok {
		response.Error(c, http.StatusServiceUnavailable, "WorkMesh key routing unavailable")
		return
	}
	var input struct {
		KeyID       int64  `json:"key_id"`
		ExternalID  string `json:"external_id"`
		Fingerprint string `json:"key_fingerprint"`
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 4096)
	decoder := json.NewDecoder(c.Request.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil || decoder.Decode(new(any)) != io.EOF {
		response.BadRequest(c, "Invalid WorkMesh key routing binding")
		return
	}
	if err := binder.BindWorkMeshSmartRouting(c.Request.Context(), owner, input.KeyID, appID, input.ExternalID, input.Fingerprint); err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{"bound": true})
}
