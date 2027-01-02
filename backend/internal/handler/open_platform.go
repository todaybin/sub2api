// Copyright (c) 2026 WorkMesh. 保留所有权利。
package handler

import (
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

func openPlatformRequestOrigin(c *gin.Context) string {
	scheme := "http"
	if isRequestHTTPS(c) {
		scheme = "https"
	}
	return scheme + "://" + c.Request.Host
}

type openPlatformHandler struct {
	platform  *service.OpenPlatform
	payment   *service.PaymentService
	catalog   *GatewayHandler
	routeKeys *service.APIKeyService
}

func (h *PaymentHandler) Platform() *service.OpenPlatform {
	if h == nil {
		return nil
	}
	return h.paymentService.OpenPlatform()
}

func (h *PaymentHandler) RegisterOpenPlatform(v1 *gin.RouterGroup, jwt, admin, audit, userGuard, adminGuard, limit, checkoutLimit, externalLimit gin.HandlerFunc) {
	if h == nil || h.paymentService.OpenPlatform() == nil {
		return
	}
	hub := openPlatformHandler{platform: h.paymentService.OpenPlatform(), payment: h.paymentService, catalog: h.catalog, routeKeys: h.routeKeys}
	external := v1.Group("/open-platform", externalLimit)
	hub.registerApplication(external, hub.authenticate, true)
	v1.GET("/open-platform/oauth2/account", externalLimit, h.delegatedAccount)
	v1.POST("/open-platform/oauth2/account/orders", externalLimit, h.delegatedRecharge)
	v1.GET("/open-platform/oauth2/account/orders/:id", externalLimit, h.delegatedRecharge)
	v1.POST("/open-platform/oauth2/account/orders/:id/verify", externalLimit, h.delegatedRecharge)
	delegated := v1.Group("/open-platform/oauth2/applications", externalLimit)
	delegated.GET("", hub.delegatedApplications)
	delegated.POST("", hub.delegatedApplications)
	delegated.PATCH("/:app_id", hub.delegatedApplications)
	external.POST("/public/checkout/resolve", checkoutLimit, hub.resolveCheckout)
	panel := v1.Group("/user/open-platform", jwt, userGuard, limit, audit)
	hub.registerWalletAccess(external, v1.Group("/user/open-platform", jwt, userGuard, limit))
	backoffice := v1.Group("/admin/open-platform", admin, adminGuard, limit, audit, func(c *gin.Context) {
		if adminaccess.RestrictedFromContext(c.Request.Context()) != nil {
			c.AbortWithStatus(http.StatusForbidden)
		}
	})
	for _, group := range []*gin.RouterGroup{panel, backoffice} {
		isAdmin := group == backoffice
		group.GET("/applications", hub.applications(isAdmin))
		group.POST("/applications", hub.applications(isAdmin))
		apps := group.Group("/applications/:app_id")
		hub.registerApplication(apps, hub.panelApplication(isAdmin), false)
		apps.GET("/eligible-users", hub.panelApplication(isAdmin)("merchants:manage", func(c *gin.Context, a service.OpenPlatformApplication) {
			rows, err := hub.platform.EligibleMerchants(c.Request.Context(), a.ID, openPlatformCursor(c, "after"))
			openPlatformResult(c, rows, err)
		}))
		apps.GET("/keys", hub.panelApplication(isAdmin)("app:read", hub.keys))
		apps.POST("/keys", hub.panelApplication(isAdmin)("app:read", hub.keys))
		apps.DELETE("/keys/:key_id", hub.panelApplication(isAdmin)("app:read", hub.revokeKey))
	}
	owner := panel.Group("/applications/:app_id")
	access := hub.panelApplication(false)
	owner.PATCH("", access("", hub.editApplication))
	owner.POST("/activate", access("", hub.activateApplication))
	owner.GET("/inference-groups", access("", hub.allowedGroups))
	owner.PUT("/inference-group", access("", hub.bindGroup))
	owner.POST("/keys/:key_id/reveal", access("", hub.reveal))
	owner.GET("/keys/:key_id/models", access("", hub.keyModels))
	backoffice.POST("/portal-applications", hub.portalApplications)
	backoffice.PATCH("/applications/:app_id", hub.review)
	backoffice.PUT("/applications/:app_id/inference-group", hub.inferenceKey)
	backoffice.GET("/applications/:app_id/inference-groups", hub.panelApplication(true)("app:read", func(c *gin.Context, a service.OpenPlatformApplication) {
		groups, err := hub.platform.InferenceGroups(c.Request.Context(), a.ID)
		openPlatformResult(c, groups, err)
	}))

	backoffice.GET("/applications/:app_id/video-tasks", hub.panelApplication(true)("app:read", func(c *gin.Context, a service.OpenPlatformApplication) {
		rows, err := hub.platform.VideoRecoveryTasks(c.Request.Context(), a.ID, c.Query("before"))
		openPlatformResult(c, rows, err)
	}))
	backoffice.POST("/applications/:app_id/video-tasks/:reservation_id/resolve", hub.panelApplication(true)("app:read", func(c *gin.Context, a service.OpenPlatformApplication) {
		var input service.OpenPlatformVideoResolution
		if !openPlatformBody(c, &input) {
			return
		}
		err := hub.platform.ResolveVideo(c.Request.Context(), a.ID, c.Param("reservation_id"), input)
		openPlatformResult(c, gin.H{"resolved": err == nil}, err)
	}))
	backoffice.GET("/recharge-packages", hub.packages(true))
	backoffice.POST("/recharge-packages", hub.packages(true))
	backoffice.GET("/recharge-packages/:package_id", hub.packages(true))
	backoffice.PATCH("/recharge-packages/:package_id", hub.packages(true))
	backoffice.PATCH("/recharge-packages/:package_id/status", hub.packageStatus)
	backoffice.GET("/recharge-orders", hub.adminOrders)
	backoffice.POST("/recharge-orders/:order_id/verify", hub.adminOrders)
	backoffice.POST("/recharge-orders/:order_id/retry", hub.adminOrders)
	backoffice.POST("/recharge-orders/:order_id/refund", hub.adminOrders)
	backoffice.POST("/recharge-orders/:order_id/refund/query", hub.adminOrders)
}

type openPlatformAction func(*gin.Context, service.OpenPlatformApplication)
type openPlatformAccess func(string, openPlatformAction) gin.HandlerFunc

func (h openPlatformHandler) registerApplication(group *gin.RouterGroup, access openPlatformAccess, authenticatedWithApplicationKey bool) {
	if authenticatedWithApplicationKey {
		group.GET("/owner-allocations/check", access("owner:allocate", func(c *gin.Context, a service.OpenPlatformApplication) {
			ok, e := h.platform.OwnerCanAllocate(c.Request.Context(), a.ID, c.Query("points"))
			openPlatformResult(c, gin.H{"sufficient": ok}, e)
		}))
		group.GET("/owner-allocations", access("owner:allocate", func(c *gin.Context, a service.OpenPlatformApplication) {
			v, e := h.platform.OwnerAllocate(c.Request.Context(), a.ID, c.Query("merchant_transfer_no"), "query", "", 0)
			openPlatformResult(c, v, e)
		}))
		group.POST("/owner-allocations", access("owner:allocate", func(c *gin.Context, a service.OpenPlatformApplication) {
			var input struct {
				Number   string `json:"merchant_transfer_no"`
				Merchant int64  `json:"merchant_id"`
				Points   string `json:"points"`
				Op       string `json:"action"`
			}
			if !openPlatformBody(c, &input) {
				return
			}
			v, e := h.platform.OwnerAllocate(c.Request.Context(), a.ID, input.Number, input.Op, input.Points, input.Merchant)
			openPlatformResult(c, v, e)
		}))
	}
	group.GET("/app", access("app:read", func(c *gin.Context, a service.OpenPlatformApplication) { response.Success(c, a) }))
	group.GET("/inference-group", access("app:read", func(c *gin.Context, a service.OpenPlatformApplication) {
		group, err := h.platform.BoundInferenceGroup(c.Request.Context(), a)
		openPlatformResult(c, group, err)
	}))
	group.GET("/wallet", access("app:read", h.wallet))
	group.GET("/wallet/ledger", access("app:read", h.ledger))
	h.registerAccounts(group, access)
	group.GET("/users", access("merchants:manage", h.merchants))
	group.POST("/users", access("merchants:manage", h.merchants))
	group.GET("/users/:merchant_id", access("merchants:manage", h.merchants))
	group.PATCH("/users/:merchant_id", access("merchants:manage", h.merchants))
	group.GET("/users/:merchant_id/wallet", access("merchants:manage", func(c *gin.Context, a service.OpenPlatformApplication) {
		id, ok := openPlatformID(c, "merchant_id")
		if !ok {
			return
		}
		wallet, err := h.platform.Wallet(c.Request.Context(), a.ID, id)
		openPlatformResult(c, wallet, err)
	}))
	group.GET("/users/:merchant_id/ledger", access("merchants:manage", h.ledger))
	group.POST("/users/:merchant_id/allocate", access("points:transfer", h.transfer("allocate")))
	group.POST("/users/:merchant_id/reclaim", access("points:transfer", h.transfer("reclaim")))
	group.GET("/payment-methods", access("recharge", func(c *gin.Context, _ service.OpenPlatformApplication) {
		id, ok := openPlatformQueryID(c, "package_id")
		if !ok {
			return
		}
		methods, err := h.payment.OpenPlatformPaymentMethods(c.Request.Context(), id)
		openPlatformResult(c, methods, err)
	}))
	group.GET("/recharge-packages", access("recharge", func(c *gin.Context, _ service.OpenPlatformApplication) { h.packages(false)(c) }))
	group.GET("/recharge-orders", access("recharge", h.orders))
	group.GET("/recharge-orders/:order_id", access("recharge", h.orders))
	group.POST("/recharge-orders", access("recharge", func(c *gin.Context, a service.OpenPlatformApplication) {
		h.createRechargeOrder(c, a, authenticatedWithApplicationKey)
	}))
	group.POST("/recharge-orders/:order_id/verify", access("recharge", h.orders))
	group.GET("/usage", access("usage:read", h.usage))
	group.GET("/usage/summary", access("usage:read", h.usage))
	group.GET("/usage/:usage_id", access("usage:read", h.usage))
	group.GET("/events", access("usage:read", h.events))
	group.GET("/billing-webhook", access("webhook:manage", h.webhook))
	group.PUT("/billing-webhook", access("webhook:manage", h.webhook))
	group.GET("/billing-webhook/deliveries", access("webhook:manage", h.deliveries))
}

func openPlatformResult(c *gin.Context, value any, err error) {
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, value)
}

func openPlatformBody(c *gin.Context, into any) bool {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 16384)
	decoder := json.NewDecoder(c.Request.Body)
	decoder.DisallowUnknownFields()
	if decoder.Decode(into) != nil || decoder.Decode(new(any)) != io.EOF {
		response.BadRequest(c, "开放平台请求参数无效")
		return false
	}
	return true
}

func openPlatformID(c *gin.Context, key string) (int64, bool) {
	raw := c.Param(key)
	if raw == "" {
		return 0, true
	}
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || id <= 0 {
		response.BadRequest(c, "开放平台资源编号无效")
		return 0, false
	}
	return id, true
}

func openPlatformCursor(c *gin.Context, key string) int64 {
	value, _ := strconv.ParseInt(c.Query(key), 10, 64)
	return max(0, value)
}

func (h openPlatformHandler) authenticate(scope string, action openPlatformAction) gin.HandlerFunc {
	return func(c *gin.Context) {
		token, _ := strings.CutPrefix(c.GetHeader("Authorization"), "Bearer ")
		app, err := h.platform.Authenticate(c.Request.Context(), token, scope)
		if err != nil {
			response.ErrorFrom(c, err)
			return
		}
		action(c, app)
	}
}

func (h openPlatformHandler) panelApplication(admin bool) openPlatformAccess {
	return func(_ string, action openPlatformAction) gin.HandlerFunc {
		return func(c *gin.Context) {
			appID, ok := openPlatformID(c, "app_id")
			if !ok {
				return
			}
			owner := int64(0)
			if !admin {
				subject, ok := requireAuth(c)
				if !ok {
					return
				}
				owner = subject.UserID
			}
			app, err := h.platform.Application(c.Request.Context(), appID, owner)
			if err != nil {
				response.ErrorFrom(c, err)
				return
			}
			action(c, app)
		}
	}
}

func (h openPlatformHandler) applications(admin bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		ctx := c.Request.Context()
		owner := int64(0)
		if !admin {
			subject, ok := requireAuth(c)
			if !ok {
				return
			}
			owner = subject.UserID
		}
		if c.Request.Method == http.MethodGet {
			var appID int64
			if admin {
				for _, field := range []string{"owner_id", "app_id"} {
					if raw, ok := c.GetQuery(field); ok {
						id, err := strconv.ParseInt(raw, 10, 64)
						if err != nil || id <= 0 || strconv.FormatInt(id, 10) != raw || len(c.QueryArray(field)) != 1 {
							response.BadRequest(c, "账号或应用编号无效")
							return
						}
						if field == "owner_id" {
							owner = id
						} else {
							appID = id
						}
					}
				}
			}
			apps, err := h.platform.FilterApplications(ctx, owner, openPlatformCursor(c, "before"), appID)
			openPlatformResult(c, apps, err)
			return
		}
		var input service.OpenPlatformApplicationInput
		if !openPlatformBody(c, &input) {
			return
		}
		if !admin {
			input.OwnerID = owner
		}
		input.CreationID = c.GetHeader("Idempotency-Key")
		app, err := h.platform.CreateApplication(ctx, input, admin)
		openPlatformResult(c, app, err)
	}
}

func (h openPlatformHandler) review(c *gin.Context) {
	id, ok := openPlatformID(c, "app_id")
	if !ok {
		return
	}
	var input struct {
		Status string `json:"status"`
		Reason string `json:"reason"`
	}
	if !openPlatformBody(c, &input) {
		return
	}
	app, err := h.platform.SetApplicationStatus(c.Request.Context(), id, input.Status, input.Reason)
	openPlatformResult(c, app, err)
}

func (h openPlatformHandler) keys(c *gin.Context, a service.OpenPlatformApplication) {
	ctx := c.Request.Context()
	if c.Request.Method == http.MethodGet {
		keys, err := h.platform.ListKeys(ctx, a.ID, openPlatformCursor(c, "before"))
		h.routeKeys.ApplicationConcurrency(ctx, keys)
		openPlatformResult(c, keys, err)
		return
	}
	var input struct {
		Name   string   `json:"name"`
		Scopes []string `json:"scopes"`
	}
	if !openPlatformBody(c, &input) {
		return
	}
	key, err := h.platform.IssueKey(ctx, a.ID, input.Name, input.Scopes)
	c.Header("Cache-Control", "no-store")
	openPlatformResult(c, key, err)
}

func (h openPlatformHandler) revokeKey(c *gin.Context, a service.OpenPlatformApplication) {
	id, ok := openPlatformID(c, "key_id")
	if !ok {
		return
	}
	openPlatformResult(c, nil, h.platform.RevokeKey(c.Request.Context(), a.ID, id))
}

func (h openPlatformHandler) wallet(c *gin.Context, a service.OpenPlatformApplication) {
	w, err := h.platform.Wallet(c.Request.Context(), a.ID, 0)
	openPlatformResult(c, w, err)
}

func (h openPlatformHandler) ledger(c *gin.Context, a service.OpenPlatformApplication) {
	id, ok := openPlatformID(c, "merchant_id")
	if !ok {
		return
	}
	items, err := h.platform.Ledger(c.Request.Context(), a.ID, id, openPlatformCursor(c, "before"))
	openPlatformResult(c, items, err)
}

func (h openPlatformHandler) merchants(c *gin.Context, a service.OpenPlatformApplication) {
	ctx := c.Request.Context()
	id, ok := openPlatformID(c, "merchant_id")
	if !ok {
		return
	}
	switch c.Request.Method {
	case http.MethodPost:
		var input struct {
			UserID     int64  `json:"user_id"`
			ExternalID string `json:"external_user_id"`
		}
		if !openPlatformBody(c, &input) {
			return
		}
		m, err := h.platform.BindMerchant(ctx, a.ID, input.UserID, input.ExternalID)
		openPlatformResult(c, m, err)
	case http.MethodPatch:
		var input struct {
			Enabled *bool `json:"enabled"`
		}
		if !openPlatformBody(c, &input) {
			return
		}
		if input.Enabled == nil {
			response.BadRequest(c, "缺少子商户状态")
			return
		}
		m, err := h.platform.Merchant(ctx, a.ID, id, input.Enabled)
		openPlatformResult(c, m, err)
	default:
		if id != 0 {
			m, err := h.platform.Merchant(ctx, a.ID, id, nil)
			openPlatformResult(c, m, err)
			return
		}
		rows, err := h.platform.Merchants(ctx, a.ID, openPlatformCursor(c, "before"))
		openPlatformResult(c, rows, err)
	}
}

func (h openPlatformHandler) transfer(direction string) openPlatformAction {
	return func(c *gin.Context, a service.OpenPlatformApplication) {
		id, ok := openPlatformID(c, "merchant_id")
		if !ok {
			return
		}
		var input struct {
			Number string `json:"merchant_transfer_no"`
			Points string `json:"points"`
		}
		if !openPlatformBody(c, &input) {
			return
		}
		item, err := h.platform.Transfer(c.Request.Context(), a.ID, id, direction, input.Number, input.Points)
		openPlatformResult(c, item, err)
	}
}

func (h openPlatformHandler) packages(admin bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		ctx := c.Request.Context()
		id, ok := openPlatformID(c, "package_id")
		if !ok {
			return
		}
		if c.Request.Method != http.MethodGet {
			var p service.OpenPlatformPackage
			if !openPlatformBody(c, &p) {
				return
			}
			if p.Name == "" && p.Currency == "" {
				saved, err := h.platform.SavePackagePricing(ctx, id, p.Price, p.Points)
				openPlatformResult(c, saved, err)
				return
			}
			saved, err := h.platform.SavePackage(ctx, id, p)
			openPlatformResult(c, saved, err)
			return
		}
		if id != 0 {
			p, err := h.platform.Package(ctx, id)
			openPlatformResult(c, p, err)
			return
		}
		p, err := h.platform.Packages(ctx, admin, int(min(100000, openPlatformCursor(c, "offset"))))
		openPlatformResult(c, p, err)
	}
}

func (h openPlatformHandler) packageStatus(c *gin.Context) {
	id, ok := openPlatformID(c, "package_id")
	if !ok {
		return
	}
	var input struct {
		Enabled *bool `json:"enabled"`
	}
	if !openPlatformBody(c, &input) {
		return
	}
	if input.Enabled == nil {
		response.BadRequest(c, "缺少套餐上架状态")
		return
	}
	item, err := h.platform.SetPackageEnabled(c.Request.Context(), id, *input.Enabled)
	openPlatformResult(c, item, err)
}

func openPlatformQueryID(c *gin.Context, name string) (int64, bool) {
	raw := c.Query(name)
	if raw == "" {
		return 0, true
	}
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || id <= 0 {
		response.BadRequest(c, "无效的 "+name)
		return 0, false
	}
	return id, true
}

func (h openPlatformHandler) orders(c *gin.Context, a service.OpenPlatformApplication) {
	ctx := c.Request.Context()
	id, ok := openPlatformID(c, "order_id")
	if !ok {
		return
	}
	if id > 0 {
		if c.Request.Method == http.MethodPost {
			item, err := h.payment.VerifyOpenPlatformRecharge(ctx, a.ID, id)
			openPlatformResult(c, item, err)
			return
		}
		item, err := h.platform.RechargeOrder(ctx, a.ID, id, "")
		openPlatformResult(c, item, err)
		return
	}
	items, err := h.platform.RechargeOrders(ctx, a.ID, openPlatformCursor(c, "before"), openPlatformCursor(c, "package_id"), c.Query("merchant_order_no"), c.Query("status"))
	openPlatformResult(c, items, err)
}

func (h openPlatformHandler) createRechargeOrder(c *gin.Context, a service.OpenPlatformApplication, authenticatedWithApplicationKey bool) {
	var input service.OpenPlatformRechargeInput
	if !openPlatformBody(c, &input) {
		return
	}
	if authenticatedWithApplicationKey && input.AutoAllocate {
		token, _ := strings.CutPrefix(c.GetHeader("Authorization"), "Bearer ")
		if _, err := h.platform.Authenticate(c.Request.Context(), token, "points:transfer"); err != nil {
			response.ErrorFrom(c, err)
			return
		}
	}
	order, err := h.payment.CreateOpenPlatformRecharge(c.Request.Context(), a, input, service.CreateOrderRequest{
		ClientIP: c.ClientIP(), SrcHost: c.Request.Host, SrcURL: openPlatformRequestOrigin(c), Locale: c.GetHeader("Accept-Language"),
	}, authenticatedWithApplicationKey)
	c.Header("Cache-Control", "no-store")
	openPlatformResult(c, order, err)
}

func (h openPlatformHandler) adminOrders(c *gin.Context) {
	ctx := c.Request.Context()
	id, ok := openPlatformID(c, "order_id")
	if !ok {
		return
	}
	if id == 0 {
		items, err := h.platform.RechargeOrders(ctx, openPlatformCursor(c, "app_id"), openPlatformCursor(c, "before"), openPlatformCursor(c, "package_id"), c.Query("merchant_order_no"), c.Query("status"))
		openPlatformResult(c, items, err)
		return
	}
	if strings.HasSuffix(c.FullPath(), "/refund/query") {
		if _, err := h.platform.RechargeOrder(ctx, 0, id, ""); err != nil {
			response.ErrorFrom(c, err)
			return
		}
		result, err := h.payment.QueryAndFinalizeRefund(ctx, id)
		openPlatformResult(c, result, err)
		return
	}
	if strings.HasSuffix(c.FullPath(), "/refund") {
		var input struct {
			Reason string `json:"reason"`
		}
		if !openPlatformBody(c, &input) {
			return
		}
		result, err := h.payment.RefundOpenPlatformRecharge(ctx, id, input.Reason)
		openPlatformResult(c, result, err)
		return
	}
	if strings.HasSuffix(c.FullPath(), "/retry") {
		if _, err := h.platform.RechargeOrder(ctx, 0, id, ""); err != nil {
			response.ErrorFrom(c, err)
			return
		}
		openPlatformResult(c, nil, h.payment.RetryFulfillment(ctx, id))
		return
	}
	item, err := h.payment.VerifyOpenPlatformRecharge(ctx, 0, id)
	openPlatformResult(c, item, err)
}

func (h openPlatformHandler) inferenceKey(c *gin.Context) {
	id, ok := openPlatformID(c, "app_id")
	if !ok {
		return
	}
	var input struct {
		KeyID int64 `json:"group_id"`
	}
	if !openPlatformBody(c, &input) {
		return
	}
	openPlatformResult(c, nil, h.platform.SetInferenceGroup(c.Request.Context(), id, input.KeyID))
}

func (h openPlatformHandler) usage(c *gin.Context, a service.OpenPlatformApplication) {
	ctx := c.Request.Context()
	id, ok := openPlatformID(c, "usage_id")
	if !ok {
		return
	}
	external, err := service.OpenPlatformExternalID(c.Query("external_user_id"), "")
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	readTime := func(field string) (*time.Time, bool) {
		if value := c.Query(field); value != "" {
			parsed, err := time.Parse(time.RFC3339, value)
			if err != nil {
				response.BadRequest(c, "时间范围应使用 RFC3339")
				return nil, false
			}
			return &parsed, true
		}
		return nil, true
	}
	from, ok := readTime("from")
	if !ok {
		return
	}
	to, ok := readTime("to")
	if !ok {
		return
	}
	model := c.Query("model")
	walletType := c.Query("wallet_type")
	merchantID, ok := openPlatformQueryID(c, "merchant_id")
	if !ok {
		return
	}
	if (walletType != "" && walletType != "owner" && walletType != "application" && walletType != "merchant") ||
		(walletType == "merchant") != (merchantID > 0) {
		response.BadRequest(c, "wallet_type 必须为 owner、application 或 merchant，子商户查询须指定 merchant_id")
		return
	}
	var walletID int64
	if walletType == "owner" {
		walletID = -1
	} else if walletType != "" {
		wallet, err := h.platform.Wallet(ctx, a.ID, merchantID)
		if err != nil {
			openPlatformResult(c, nil, err)
			return
		}
		walletID = wallet.ID
	}
	if strings.HasSuffix(c.FullPath(), "/summary") {
		item, err := h.platform.UsageSummary(ctx, a.ID, external, model, from, to, walletID)
		openPlatformResult(c, item, err)
		return
	}
	rows, err := h.platform.Usage(ctx, a.ID, id, openPlatformCursor(c, "before"), external, model, from, to, walletID)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	if id > 0 {
		if len(rows) == 0 {
			response.NotFound(c, "用量记录不存在")
			return
		}
		response.Success(c, rows[0])
		return
	}
	response.Success(c, rows)
}

func (h openPlatformHandler) events(c *gin.Context, a service.OpenPlatformApplication) {
	after := openPlatformCursor(c, "after")
	items, err := h.platform.Events(c.Request.Context(), a.ID, after)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	more := len(items) > 100
	if more {
		items = items[:100]
	}
	if len(items) > 0 {
		after = items[len(items)-1].ID
	}
	response.Success(c, gin.H{"items": items, "next_cursor": after, "has_more": more})
}

func (h openPlatformHandler) webhook(c *gin.Context, a service.OpenPlatformApplication) {
	ctx := c.Request.Context()
	if c.Request.Method == http.MethodGet {
		hook, err := h.platform.Webhook(ctx, a.ID)
		openPlatformResult(c, hook, err)
		return
	}
	var input struct {
		URL     string `json:"url"`
		Enabled bool   `json:"enabled"`
	}
	if !openPlatformBody(c, &input) {
		return
	}
	c.Header("Cache-Control", "no-store")
	hook, err := h.payment.SaveOpenPlatformWebhook(ctx, a.ID, input.URL, input.Enabled)
	openPlatformResult(c, hook, err)
}

func (h openPlatformHandler) deliveries(c *gin.Context, a service.OpenPlatformApplication) {
	rows, err := h.platform.Deliveries(c.Request.Context(), a.ID, openPlatformCursor(c, "before"))
	openPlatformResult(c, rows, err)
}

func (h openPlatformHandler) resolveCheckout(c *gin.Context) {
	var input struct {
		Ticket       string `json:"ticket"`
		Verify       bool   `json:"verify"`
		WechatResume string `json:"wechat_resume_token,omitempty"`
	}
	if !openPlatformBody(c, &input) {
		return
	}
	c.Header("Cache-Control", "no-store")
	item, err := h.payment.ResolveOpenPlatformCheckout(c.Request.Context(), input.Ticket, input.Verify, isWeChatBrowser(c), input.WechatResume)
	openPlatformResult(c, item, err)
}
