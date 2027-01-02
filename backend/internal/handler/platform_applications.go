// 版权所有 (c) 2026 WorkMesh。保留所有权利。
package handler

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"io"
	"net"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"
)

// ConfigureApplicationCatalog 复用网关的真实模型目录和路由分组。
func (h *PaymentHandler) ConfigureApplicationCatalog(g *GatewayHandler, k *service.APIKeyService) {
	if h != nil {
		h.catalog = g
		h.routeKeys = k
	}
}

type delegatedGrant struct {
	Client   string `json:"client_id"`
	Scope    string `json:"scope"`
	External string `json:"external_id"`
	Audience string `json:"audience"`
}

func (g delegatedGrant) allows(method string) bool {
	if g.Audience != "sub2api" || g.Client == "" || !service.IsPortalPersonalAccount(g.External) {
		return false
	}
	var scope string
	switch method {
	case "GET":
		scope = "sub2api:applications:read"
	case "POST", "PATCH":
		scope = "sub2api:applications:write"
	default:
		return false
	}
	return slices.Contains(strings.Fields(g.Scope), scope)
}

// 只在建立平台 TCP 连接超时时重拨，不重发授权码、令牌或业务请求。
func dialPlatform(ctx context.Context, network, address string) (net.Conn, error) {
	d := &net.Dialer{Timeout: 1500 * time.Millisecond, KeepAlive: 30 * time.Second}
	return dialPlatformWith(ctx, network, address, d.DialContext)
}

func dialPlatformWith(ctx context.Context, network, address string, dial func(context.Context, string, string) (net.Conn, error)) (net.Conn, error) {
	for attempt := 1; ; attempt++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		conn, err := dial(ctx, network, address)
		var ne net.Error
		if err == nil || attempt >= 5 || !errors.As(err, &ne) || !ne.Timeout() {
			return conn, err
		}
	}
}

var introspectionClient = func() *http.Client {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.DialContext = dialPlatform
	t.MaxConnsPerHost = 16
	return &http.Client{Transport: t, Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}()

func delegatedIdentity(c *gin.Context, account bool) (delegatedGrant, bool) {
	var g delegatedGrant
	c.Header("Cache-Control", "no-store")
	token, ok := strings.CutPrefix(c.GetHeader("Authorization"), "Bearer ")
	if !ok || len(token) != 43 || len(c.Request.Header.Values("Authorization")) != 1 {
		response.ErrorWithDetails(c, 401, "请重新登录", "INVALID_TOKEN", nil)
		return g, false
	}
	unavailable := func() (delegatedGrant, bool) {
		response.ErrorWithDetails(c, 503, "平台授权服务暂不可用", "AUTHORIZATION_UNAVAILABLE", nil)
		return g, false
	}
	key := os.Getenv("ZOOMTK_SUB2API_INTROSPECTION_SECRET")
	if len(key) < 32 {
		return unavailable()
	}
	req, err := http.NewRequestWithContext(c.Request.Context(), "POST", platformAPI+"/sub2api/introspect", nil)
	if err != nil {
		return unavailable()
	}
	req.Header.Set("X-Sub2API-Service", key)
	req.Header.Set("Authorization", "Bearer "+token)
	res, err := introspectionClient.Do(req)
	if err != nil {
		return unavailable()
	}
	defer res.Body.Close()
	if res.StatusCode == 401 {
		response.ErrorWithDetails(c, 401, "授权无效或已过期，请重新授权", "TOKEN_EXPIRED", nil)
		return g, false
	}
	if res.StatusCode == 403 {
		response.ErrorWithDetails(c, 403, "客户端没有 Sub2API 权限", "CLIENT_NOT_AUTHORIZED", nil)
		return g, false
	}
	if res.StatusCode != 200 || json.NewDecoder(io.LimitReader(res.Body, 4096)).Decode(&g) != nil {
		return unavailable()
	}
	if account {
		if !g.allowsAccount() {
			response.ErrorWithDetails(c, 403, "请单独授权账号服务", "INSUFFICIENT_SCOPE", nil)
			return g, false
		}
	} else if !g.allows(c.Request.Method) {
		response.ErrorWithDetails(c, 403, "缺少应用管理权限", "INSUFFICIENT_SCOPE", nil)
		return g, false
	}
	return g, true
}

func applicationSummary(a service.OpenPlatformApplication) gin.H {
	return gin.H{"id": a.ID, "name": a.Name, "mode": a.Mode, "created_at": a.CreatedAt, "smart_routing": a.Smart, "status": a.Status, "permissions": a.Permissions, "masked_key": a.MaskedKey, "version": a.Version}
}

// 该入口只收发应用元数据，不能复用商城或面板的密钥路由。
func (h openPlatformHandler) delegatedApplications(c *gin.Context) {
	g, ok := delegatedIdentity(c, false)
	if !ok {
		return
	}
	ctx := c.Request.Context()
	owner, err := h.platform.PlatformOwner(ctx, g.External)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	var a service.OpenPlatformApplication
	switch c.Request.Method {
	case "GET":
		rows, e := h.platform.ListApplications(ctx, owner, openPlatformCursor(c, "before"))
		if e != nil {
			response.ErrorFrom(c, e)
			return
		}
		out := make([]gin.H, 0, len(rows))
		for _, row := range rows {
			out = append(out, applicationSummary(row))
		}
		response.Success(c, out)
		return
	case "POST":
		var in struct {
			Name        string   `json:"name"`
			Mode        string   `json:"mode"`
			Permissions []string `json:"permissions"`
		}
		if !openPlatformBody(c, &in) {
			return
		}

		a, err = h.platform.CreateApplication(ctx, service.OpenPlatformApplicationInput{OwnerID: owner, Name: in.Name, Mode: in.Mode, Permissions: in.Permissions, SourceClient: g.Client, CreationID: c.GetHeader("Idempotency-Key")}, false)
	case "PATCH":
		id, ok := openPlatformID(c, "app_id")
		if !ok {
			return
		}
		var in service.ApplicationEdit
		if !openPlatformBody(c, &in) {
			return
		}
		a, err = h.platform.EditApplication(ctx, owner, id, in)
	default:
		c.AbortWithStatus(405)
		return
	}
	openPlatformResult(c, applicationSummary(a), err)
}
func (h openPlatformHandler) editApplication(c *gin.Context, a service.OpenPlatformApplication) {
	var in service.ApplicationEdit
	if !openPlatformBody(c, &in) {
		return
	}
	updated, e := h.platform.EditApplication(c.Request.Context(), a.OwnerID, a.ID, in)
	openPlatformResult(c, updated, e)
}
func (h openPlatformHandler) activateApplication(c *gin.Context, a service.OpenPlatformApplication) {
	openPlatformResult(c, nil, h.platform.ActivateApplication(c.Request.Context(), a.OwnerID, a.ID))
}
func (h openPlatformHandler) allowedGroups(c *gin.Context, a service.OpenPlatformApplication) {
	rows, e := h.platform.InferenceGroups(c.Request.Context(), a.ID)
	openPlatformResult(c, rows, e)
}
func (h openPlatformHandler) bindGroup(c *gin.Context, a service.OpenPlatformApplication) {
	h.inferenceKey(c)
}
func (h openPlatformHandler) reveal(c *gin.Context, a service.OpenPlatformApplication) {
	c.Header("Cache-Control", "no-store")
	id, ok := openPlatformID(c, "key_id")
	if !ok {
		return
	}
	secret, err := h.platform.RevealApplicationKey(c.Request.Context(), a.OwnerID, a.ID, id)
	openPlatformResult(c, gin.H{"secret": secret}, err)
}
func (h openPlatformHandler) keyModels(c *gin.Context, a service.OpenPlatformApplication) {
	id, ok := openPlatformID(c, "key_id")
	if !ok {
		return
	}
	rows, e := h.applicationModels(c.Request.Context(), a, id)
	openPlatformResult(c, rows, e)
}
func (h openPlatformHandler) applicationModels(ctx context.Context, a service.OpenPlatformApplication, id int64) ([]string, error) {
	if h.catalog == nil || h.routeKeys == nil || a.InferenceKeyID == nil || (!a.Smart && a.InferenceGroupID == nil) {
		return nil, service.ErrGroupNotAllowed
	}
	if err := h.platform.CheckModelKey(ctx, a, id); err != nil {
		return nil, err
	}
	k, err := h.routeKeys.GetByID(ctx, *a.InferenceKeyID)
	if err != nil {
		return nil, err
	}
	if a.Smart {
		if k == nil || !k.IsActive() || k.UserID != a.OwnerID || k.RoutingMode != "smart" || k.RoutingStrategy != "auto" {
			return nil, service.ErrGroupNotAllowed
		}
		if e := h.routeKeys.PrepareApplicationGroups(ctx, k, false); e != nil {
			return nil, e
		}
		return h.catalog.smartApplicationModels(ctx, k), nil
	}
	if k == nil || !k.IsActive() || k.UserID != a.OwnerID || k.Group == nil || k.Group.ID != *a.InferenceGroupID || !k.Group.IsExclusive {
		return nil, service.ErrGroupNotAllowed
	}
	return h.catalog.ApplicationModelIDs(ctx, k.Group), nil
}

// ApplicationModelIDs 为应用面板、公开目录和推理准入提供同一份专属模型列表。
func (h *GatewayHandler) ApplicationModelIDs(ctx context.Context, g *service.Group) []string {
	if g == nil || !g.IsExclusive {
		return []string{}
	}
	var ids []string
	if g.Platform == service.PlatformComposite {
		ids = h.compositeCatalog(ctx, &g.ID, "", true, true)
	} else {
		ids = h.gatewayService.GetApplicationModels(ctx, &g.ID, g.Platform)
	}
	if g.Platform == service.PlatformAnthropic && len(ids) > 0 {
		ids = h.gatewayService.ExpandAnthropicLongContextModels(ctx, g, ids)
	}
	if g.ModelAllowlistEnabled() {
		ids = g.ModelAllowlist.FilterForListing(ids)
	}
	filter := h.gatewayService.ChannelModelFilter(ctx, &g.ID)
	return append([]string{}, filter.FilterIDs(ids)...)
}

// 目录与推理共用专属模型准入，不能从普通模型目录补全。
func (h *GatewayHandler) smartApplicationModels(ctx context.Context, key *service.APIKey) []string {
	out := []string{}
	for _, group := range key.SmartGroups {
		out = append(out, h.ApplicationModelIDs(ctx, group)...)
	}
	slices.Sort(out)
	return slices.Compact(out)
}

func (g delegatedGrant) allowsAccount() bool {
	return g.Audience == "sub2api" && g.Client != "" && service.IsPortalPersonalAccount(g.External) && (g.Scope == "openid profile sub2api:account:read" || g.Scope == personalCheckoutScope)
}

const personalCheckoutScope = "openid profile sub2api:account:read sub2api:account:recharge"

// 只接受独立账号服务授权，不能通过请求指定充值目标。
func (h *PaymentHandler) delegatedRecharge(c *gin.Context) {
	g, ok := delegatedIdentity(c, true)
	if !ok {
		return
	}
	if g.Scope != personalCheckoutScope {
		response.Error(c, 403, "请重新确认账号服务")
		return
	}
	ctx := c.Request.Context()
	owner, err := h.paymentService.OpenPlatform().PlatformOwner(ctx, g.External)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	var result any
	if c.Param("id") != "" {
		id, e := strconv.ParseInt(c.Param("id"), 10, 64)
		if e != nil || id <= 0 {
			response.Error(c, 400, "无效的订单编号")
			return
		}
		result, err = h.paymentService.PersonalStatus(ctx, owner, id, c.Request.Method == http.MethodPost)
	} else {
		var in service.PersonalCheckout
		dec := json.NewDecoder(io.LimitReader(c.Request.Body, 4096))
		dec.DisallowUnknownFields()
		if dec.Decode(&in) != nil || dec.Decode(new(any)) != io.EOF {
			response.Error(c, 400, "无效的充值请求")
			return
		}
		result, err = h.paymentService.CreatePersonalCheckout(ctx, owner, in, c.ClientIP())
	}
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	response.Success(c, result)
}

func (h *PaymentHandler) delegatedAccount(c *gin.Context) {
	g, ok := delegatedIdentity(c, true)
	if !ok {
		return
	}
	ctx := c.Request.Context()
	platform := h.paymentService.OpenPlatform()
	owner, err := platform.PlatformOwner(ctx, g.External)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	app := openPlatformCursor(c, "app_id")
	report, err := platform.AccountPoints(ctx, owner, app, openPlatformCursor(c, "before"), openPlatformCursor(c, "transfer_before"))
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	plans, err := h.configService.ListPlansForSale(ctx)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	items := make([]gin.H, 0)
	for _, p := range plans {
		if p.ForSale {
			items = append(items, gin.H{"id": p.ID, "name": p.Name, "group_id": p.GroupID, "price": p.Price, "currency": p.Currency})
		}
	}
	offset := int(min(100000, openPlatformCursor(c, "package_offset")))
	packs, err := platform.Packages(ctx, false, offset)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	orders, err := platform.PersonalHistory(ctx, owner, openPlatformCursor(c, "order_before"))
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	methods := []string{}
	if g.Scope == personalCheckoutScope {
		quantity, e := strconv.ParseInt(c.DefaultQuery("quantity", "1"), 10, 64)
		if e != nil || quantity < 1 || quantity > 99 {
			response.Error(c, 400, "购买份数应为 1 至 99 的整数")
			return
		}
		available, e := h.paymentService.PersonalPaymentMethods(ctx, openPlatformCursor(c, "package_id"), quantity)
		if e == nil {
			for _, m := range available {
				if m.Method == "wxpay" || m.Method == "alipay" {
					methods = append(methods, m.Method)
				}
			}
		}
	}
	c.Header("Cache-Control", "no-store")
	response.Success(c, gin.H{"account": report, "plans": items, "packages": packs, "package_offset": offset, "orders": orders, "methods": methods, "can_recharge": g.Scope == personalCheckoutScope})
}
