// Copyright (c) 2026 WorkMesh. 保留所有权利。
package handler

import (
	"net/http"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

func (h openPlatformHandler) registerAccounts(group *gin.RouterGroup, access openPlatformAccess) {
	group.GET("/account-groups", access("merchants:manage", func(c *gin.Context, a service.OpenPlatformApplication) {
		groups, err := h.platform.AccountGroups(c.Request.Context(), a.ID)
		openPlatformResult(c, groups, err)
	}))
	group.GET("/accounts", access("merchants:manage", h.accounts))
	group.POST("/accounts", access("merchants:manage", h.accounts))
	group.GET("/accounts/:merchant_id", access("merchants:manage", h.accountOnly(h.account)))
	group.PATCH("/accounts/:merchant_id", access("merchants:manage", h.accountOnly(h.updateAccount)))
	group.GET("/accounts/:merchant_id/wallet", access("merchants:manage", h.accountOnly(h.accountWallet)))
	group.GET("/accounts/:merchant_id/ledger", access("merchants:manage", h.accountOnly(h.ledger)))
	group.POST("/accounts/:merchant_id/allocate", access("points:transfer", h.accountOnly(h.transfer("allocate"))))
	group.POST("/accounts/:merchant_id/reclaim", access("points:transfer", h.accountOnly(h.transfer("reclaim"))))
	group.GET("/accounts/:merchant_id/keys", access("merchants:manage", h.accountOnly(h.accountKeys)))
	group.POST("/accounts/:merchant_id/keys", access("merchants:manage", h.accountOnly(h.accountKeys)))
	group.PUT("/accounts/:merchant_id/keys/:key_id/group", access("merchants:manage", h.accountOnly(h.updateAccountKeyGroup)))
	group.DELETE("/accounts/:merchant_id/keys/:key_id", access("merchants:manage", h.accountOnly(h.revokeAccountKey)))
}

func (h openPlatformHandler) accounts(c *gin.Context, a service.OpenPlatformApplication) {
	ctx := c.Request.Context()
	if c.Request.Method == http.MethodGet {
		rows, err := h.platform.Accounts(ctx, a.ID, openPlatformCursor(c, "before"))
		openPlatformResult(c, rows, err)
		return
	}
	var input service.OpenPlatformAccountInput
	if !openPlatformBody(c, &input) {
		return
	}
	result, err := h.platform.CreateAccount(ctx, a.ID, input)
	c.Header("Cache-Control", "no-store")
	openPlatformResult(c, result, err)
}

func (h openPlatformHandler) accountOnly(action openPlatformAction) openPlatformAction {
	return func(c *gin.Context, a service.OpenPlatformApplication) {
		id, ok := openPlatformID(c, "merchant_id")
		if !ok {
			return
		}
		if _, err := h.platform.Account(c.Request.Context(), a.ID, id); err != nil {
			response.ErrorFrom(c, err)
			return
		}
		action(c, a)
	}
}

func (h openPlatformHandler) account(c *gin.Context, a service.OpenPlatformApplication) {
	id, _ := openPlatformID(c, "merchant_id")
	item, err := h.platform.Account(c.Request.Context(), a.ID, id)
	openPlatformResult(c, item, err)
}

func (h openPlatformHandler) updateAccount(c *gin.Context, a service.OpenPlatformApplication) {
	id, _ := openPlatformID(c, "merchant_id")
	var input struct {
		Enabled *bool `json:"enabled"`
	}
	if !openPlatformBody(c, &input) {
		return
	}
	if input.Enabled == nil {
		response.BadRequest(c, "缺少第三方账号状态")
		return
	}
	item, err := h.platform.SetAccountEnabled(c.Request.Context(), a.ID, id, *input.Enabled)
	openPlatformResult(c, item, err)
}

func (h openPlatformHandler) accountWallet(c *gin.Context, a service.OpenPlatformApplication) {
	id, _ := openPlatformID(c, "merchant_id")
	wallet, err := h.platform.MemberWallet(c.Request.Context(), a.ID, id)
	openPlatformResult(c, wallet, err)
}

func (h openPlatformHandler) accountKeys(c *gin.Context, a service.OpenPlatformApplication) {
	ctx := c.Request.Context()
	id, _ := openPlatformID(c, "merchant_id")
	if c.Request.Method == http.MethodGet {
		rows, err := h.platform.AccountKeys(ctx, a.ID, id, openPlatformCursor(c, "before"))
		openPlatformResult(c, rows, err)
		return
	}
	var input service.OpenPlatformAccountKeyInput
	if !openPlatformBody(c, &input) {
		return
	}
	key, err := h.platform.IssueAccountKey(ctx, a.ID, id, input)
	c.Header("Cache-Control", "no-store")
	openPlatformResult(c, key, err)
}

func (h openPlatformHandler) updateAccountKeyGroup(c *gin.Context, a service.OpenPlatformApplication) {
	id, _ := openPlatformID(c, "merchant_id")
	keyID, ok := openPlatformID(c, "key_id")
	if !ok {
		return
	}
	var input struct {
		GroupID int64 `json:"group_id"`
	}
	if !openPlatformBody(c, &input) {
		return
	}
	key, err := h.platform.UpdateAccountKeyGroup(c.Request.Context(), a.ID, id, keyID, input.GroupID)
	openPlatformResult(c, key, err)
}

func (h openPlatformHandler) revokeAccountKey(c *gin.Context, a service.OpenPlatformApplication) {
	id, _ := openPlatformID(c, "merchant_id")
	keyID, ok := openPlatformID(c, "key_id")
	if !ok {
		return
	}
	openPlatformResult(c, nil, h.platform.RevokeAccountKey(c.Request.Context(), a.ID, id, keyID))
}
