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
	"os"
)

func (h openPlatformHandler) portalApplications(c *gin.Context) {
	if !c.GetBool(middleware.IntegrationAuthenticatedContextKey) {
		c.AbortWithStatus(http.StatusForbidden)
		return
	}
	var in struct {
		service.OpenPlatformApplicationInput
		Store      string `json:"runtime_store"`
		AppID      int64  `json:"app_id"`
		KeyID      int64  `json:"key_id"`
		GroupID    int64  `json:"group_id"`
		Before     int64  `json:"before"`
		Version    int64  `json:"version"`
		ExternalID string `json:"external_id"`
		Action     string `json:"action" binding:"required,oneof=list create details edit activate issue bind revoke reveal models runtime allocate"`
		RequestID  string `json:"request_id" binding:"omitempty,uuid"`
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 8192)
	if c.ShouldBindJSON(&in) != nil {
		response.BadRequest(c, "应用参数无效")
		return
	}
	ctx := c.Request.Context()
	if in.Action == "runtime" || in.Action == "allocate" {
		owner, e := h.platform.PlatformOwner(ctx, in.ExternalID)
		if e != nil {
			response.ErrorFrom(c, e)
			return
		}
		in.OwnerID = owner
	}
	if err := h.platform.CheckPortalOwner(ctx, in.OwnerID, in.ExternalID); err != nil {
		response.ErrorFrom(c, err)
		return
	}
	if in.Action == "list" {
		apps, err := h.platform.ListApplications(ctx, in.OwnerID, 0)
		openPlatformResult(c, apps, err)
		return
	}
	if in.Action != "create" {
		c.Header("Cache-Control", "no-store")
		if in.AppID <= 0 {
			response.BadRequest(c, "应用编号无效")
			return
		}
		app, err := h.platform.Application(ctx, in.AppID, in.OwnerID)
		if err != nil {
			response.ErrorFrom(c, err)
			return
		}
		result := gin.H{"ok": true}
		switch in.Action {
		case "allocate":
			if id := os.Getenv("UCENTER_WORKMESH_APP_ID"); id == "" || c.GetString(middleware.IntegrationAppIDContextKey) != id {
				c.AbortWithStatus(403)
				return
			}
			result["secret"], err = h.platform.OwnerAllocationKey(ctx, app.OwnerID, app.ID, in.Version, in.Store)
		case "runtime":
			result["secret"], err = h.platform.StoreRuntimeKey(ctx, app.OwnerID, app.ID, in.Version, in.Store)
		case "activate":
			err = h.platform.ActivateApplication(ctx, app.OwnerID, app.ID)
		case "edit":
			_, err = h.platform.EditApplication(ctx, app.OwnerID, app.ID, service.ApplicationEdit{Name: &in.Name, Permissions: in.Permissions, Version: in.Version})
		case "details":
			var keys []service.OpenPlatformKey
			keys, err = h.platform.ListKeys(ctx, app.ID, in.Before)
			h.routeKeys.ApplicationConcurrency(ctx, keys)
			result["keys"] = keys
			if err == nil && !app.Smart {
				result["groups"], err = h.platform.InferenceGroups(ctx, app.ID)
			}
		case "bind":
			err = h.platform.SetInferenceGroup(ctx, app.ID, in.GroupID)
		case "issue":
			_, err = h.platform.IssueKey(ctx, app.ID, in.Name, in.Permissions)
		case "revoke":
			err = h.platform.RevokeKey(ctx, app.ID, in.KeyID)
		case "models":
			result["models"], err = h.applicationModels(ctx, app, in.KeyID)
		case "reveal":
			result["secret"], err = h.platform.RevealApplicationKey(ctx, app.OwnerID, app.ID, in.KeyID)
		default:
			response.BadRequest(c, "不支持的应用操作")
			return
		}
		openPlatformResult(c, result, err)
		return
	}
	if in.RequestID == "" {
		response.BadRequest(c, "请填写请求编号")
		return
	}
	if service.DefaultIdempotencyCoordinator() == nil {
		response.ErrorFrom(c, service.ErrIdempotencyStoreUnavail)
		return
	}
	in.CreationID = in.RequestID
	hash := sha256.Sum256([]byte(in.ExternalID + ":" + in.RequestID))
	c.Request.Header.Set("Idempotency-Key", "portal-"+base64.RawURLEncoding.EncodeToString(hash[:]))
	executeUserIdempotentJSON(c, "platform.applications.create", in, service.DefaultWriteIdempotencyTTL(), func(ctx context.Context) (any, error) {
		app, err := h.platform.CreateApplication(ctx, in.OpenPlatformApplicationInput, false)
		return []service.OpenPlatformApplication{app}, err
	})
}
