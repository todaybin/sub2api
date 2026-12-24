// 版权所有 (c) 2026 WorkMesh。保留所有权利。
package handler

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"net/http"
	"strings"
)

func (h openPlatformHandler) portalApplications(c *gin.Context) {
	if !c.GetBool(middleware.IntegrationAuthenticatedContextKey) {
		c.AbortWithStatus(http.StatusForbidden)
		return
	}
	var in struct {
		service.OpenPlatformApplicationInput
		ExternalID string `json:"external_id"`
		Action     string `json:"action" binding:"required,oneof=list create"`
		RequestID  string `json:"request_id" binding:"omitempty,uuid"`
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 8192)
	if c.ShouldBindJSON(&in) != nil {
		response.BadRequest(c, "应用参数无效")
		return
	}
	ctx := c.Request.Context()
	if err := h.platform.CheckPortalOwner(ctx, in.OwnerID, in.ExternalID); err != nil {
		response.ErrorFrom(c, err)
		return
	}
	if in.Action == "list" {
		apps, err := h.platform.ListApplications(ctx, in.OwnerID, 0)
		openPlatformResult(c, apps, err)
		return
	}
	if in.RequestID == "" || strings.TrimSpace(in.Purpose) == "" {
		response.BadRequest(c, "请填写用途和请求编号")
		return
	}
	if service.DefaultIdempotencyCoordinator() == nil {
		response.ErrorFrom(c, service.ErrIdempotencyStoreUnavail)
		return
	}
	hash := sha256.Sum256([]byte(in.ExternalID + ":" + in.RequestID))
	c.Request.Header.Set("Idempotency-Key", "portal-"+base64.RawURLEncoding.EncodeToString(hash[:]))
	executeUserIdempotentJSON(c, "platform.applications.create", in, service.DefaultWriteIdempotencyTTL(), func(ctx context.Context) (any, error) {
		app, err := h.platform.CreateApplication(ctx, in.OpenPlatformApplicationInput, false)
		return []service.OpenPlatformApplication{app}, err
	})
}
