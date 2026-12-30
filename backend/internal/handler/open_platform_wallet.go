// 版权所有 (c) 2026 WorkMesh。保留所有权利。
package handler

import (
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"strings"
)

func (h openPlatformHandler) registerWalletAccess(external, panel *gin.RouterGroup) {
	external.POST("/wallet-links", h.authenticate("merchants:manage", h.walletLink))
	external.POST("/wallet-links/complete", h.authenticate("merchants:manage", h.walletLink))
	external.POST("/wallet-links/refresh", h.authenticate("merchants:manage", h.walletRefresh))
	external.GET("/my-wallet", h.walletRead)
	external.GET("/my-usage", h.walletRead)
	panel.POST("/wallet-consent", h.walletConsent)
	panel.GET("/wallets", h.myWallets)
	panel.GET("/wallets/:app_id/ledger", h.myWallets)
	panel.DELETE("/wallet-grants/:grant_id", h.myWallets)
}

func (h openPlatformHandler) walletLink(c *gin.Context, a service.OpenPlatformApplication) {
	c.Header("Cache-Control", "no-store")
	var input struct {
		Merchant  int64  `json:"merchant_id"`
		External  string `json:"external_user_id"`
		Delegated bool   `json:"delegated"`
		Code      string `json:"code"`
	}
	if !openPlatformBody(c, &input) {
		return
	}
	if input.Merchant <= 0 || a.Mode != "merchant" {
		response.BadRequest(c, "请选择已开户的子钱包")
		return
	}
	ctx := c.Request.Context()
	if strings.HasSuffix(c.FullPath(), "/complete") {
		out, e := h.platform.CompleteWalletLink(ctx, a.ID, input.Merchant, input.External, input.Code, input.Delegated)
		openPlatformResult(c, out, e)
		return
	}
	ticket, e := h.platform.StartWalletLink(ctx, a.ID, input.Merchant, input.External, input.Delegated)
	openPlatformResult(c, gin.H{"ticket": ticket}, e)
}
func (h openPlatformHandler) walletRefresh(c *gin.Context, a service.OpenPlatformApplication) {
	c.Header("Cache-Control", "no-store")
	var input struct {
		Refresh string `json:"refresh_token"`
	}
	if !openPlatformBody(c, &input) {
		return
	}
	out, e := h.platform.RotateWalletGrant(c.Request.Context(), a.ID, input.Refresh)
	openPlatformResult(c, out, e)
}
func (h openPlatformHandler) walletRead(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	token, _ := strings.CutPrefix(c.GetHeader("Authorization"), "Bearer ")
	ctx := c.Request.Context()
	_, scope, e := h.platform.WalletAccess(ctx, token, "usage:read")
	if e != nil {
		response.ErrorFrom(c, e)
		return
	}
	if strings.HasSuffix(c.FullPath(), "/my-wallet") {
		result, e := h.platform.WalletAccessBalance(ctx, scope)
		openPlatformResult(c, result, e)
		return
	}
	rows, e := h.platform.Usage(ctx, scope.AppID, 0, openPlatformCursor(c, "before"), scope.ExternalUserID, "", nil, nil, scope.WalletID)
	openPlatformResult(c, rows, e)
}
func (h openPlatformHandler) walletConsent(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	subject, ok := requireAuth(c)
	if !ok {
		return
	}
	var input struct {
		Ticket  string `json:"ticket"`
		Approve bool   `json:"approve"`
		Cap     string `json:"cap"`
	}
	if !openPlatformBody(c, &input) {
		return
	}
	out, e := h.platform.ConfirmWalletLink(c.Request.Context(), subject.UserID, c.GetString("session_id"), input.Ticket, input.Cap, input.Approve)
	openPlatformResult(c, out, e)
}
func (h openPlatformHandler) myWallets(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	subject, ok := requireAuth(c)
	if !ok {
		return
	}
	ctx := c.Request.Context()
	app, ok := openPlatformID(c, "app_id")
	if !ok {
		return
	}
	grant, ok := openPlatformID(c, "grant_id")
	if !ok {
		return
	}
	if grant > 0 {
		e := h.platform.RevokeWalletGrant(ctx, subject.UserID, grant)
		openPlatformResult(c, gin.H{"revoked": e == nil}, e)
	} else if app > 0 {
		rows, e := h.platform.LinkedLedger(ctx, subject.UserID, app, openPlatformCursor(c, "before"))
		openPlatformResult(c, rows, e)
	} else {
		rows, e := h.platform.LinkedWallets(ctx, subject.UserID)
		openPlatformResult(c, rows, e)
	}
}
