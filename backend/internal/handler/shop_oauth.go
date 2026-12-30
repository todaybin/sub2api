// 版权所有 (c) 2026 WorkMesh。保留所有权利。
package handler

import (
	"crypto/subtle"
	"encoding/json"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

const shopCookie = "__Host-zoomtk-shop"

type shopRequest struct {
	Client    string `json:"client_id"`
	Redirect  string `json:"redirect_uri"`
	State     string `json:"state"`
	Challenge string `json:"code_challenge"`
	Store     string `json:"store"`
}
type shopGrant struct {
	Request shopRequest
	Owner   int64
	Session string
}

func shopSecret(c *gin.Context) bool {
	client, secret, ok := c.Request.BasicAuth()
	expected := os.Getenv("ZOOMTK_SHOP_SECRET")
	return ok && len(expected) >= 32 && client != "" && client == os.Getenv("ZOOMTK_SHOP_CLIENT") && subtle.ConstantTimeCompare([]byte(secret), []byte(expected)) == 1
}
func (r shopRequest) valid() bool {
	u, e := url.Parse(r.Redirect)
	return e == nil && r.Client != "" && r.Client == os.Getenv("ZOOMTK_SHOP_CLIENT") && r.Redirect == os.Getenv("ZOOMTK_SHOP_CALLBACK") && u.Scheme == "https" && u.Host != "" && u.User == nil && u.Path == "/mcp/ai-assistant/oauth/callback" && u.RawQuery == "" && u.Fragment == "" && len(r.State) == 43 && len(r.Challenge) == 43 && len(r.Store) > 0 && len(r.Store) <= 150
}
func shopSave(c *gin.Context, cache *redis.Client, kind string, g shopGrant, ttl time.Duration) string {
	code := platformRandom()
	b, _ := json.Marshal(g)
	if !cache.SetNX(c.Request.Context(), "shop:"+kind+":"+platformDigest(code), b, ttl).Val() {
		return ""
	}
	return code
}
func shopRead(c *gin.Context, cache *redis.Client, kind, code string, consume bool) (shopGrant, bool) {
	var g shopGrant
	if len(code) != 43 {
		return g, false
	}
	key := "shop:" + kind + ":" + platformDigest(code)
	var v *redis.StringCmd
	if consume {
		v = cache.GetDel(c.Request.Context(), key)
	} else {
		v = cache.Get(c.Request.Context(), key)
	}
	b, e := v.Bytes()
	ok := e == nil && json.Unmarshal(b, &g) == nil && g.Request.valid()
	return g, ok
}

func (h *PaymentHandler) RegisterShopOAuth(v1 *gin.RouterGroup, cache *redis.Client, jwt, guard, audit, limit gin.HandlerFunc) {
	if h.Platform() == nil || cache == nil {
		return
	}
	hub := openPlatformHandler{platform: h.Platform(), payment: h.paymentService}
	deny := func(c *gin.Context) { c.Abort(); response.Error(c, 401, "授权已过期，请重新连接") }
	base := v1.Group("/open-platform/oauth", limit, func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		c.Header("Referrer-Policy", "no-referrer")
		if !unifiedEnabled() {
			deny(c)
			return
		}
		c.Next()
	})
	// 商城后端先登记请求，浏览器只接触一次性标识。
	base.POST("/requests", func(c *gin.Context) {
		if !shopSecret(c) {
			deny(c)
			return
		}
		var r shopRequest
		if !openPlatformBody(c, &r) {
			return
		}
		if !r.valid() {
			response.BadRequest(c, "请核对应用和回调地址")
			return
		}
		id := shopSave(c, cache, "request", shopGrant{Request: r}, 10*time.Minute)
		if id == "" {
			deny(c)
			return
		}
		response.Success(c, gin.H{"request": id})
	})
	base.GET("/authorize", func(c *gin.Context) {
		g, ok := shopRead(c, cache, "request", c.Query("request"), true)
		if !ok {
			deny(c)
			return
		}
		cookie := shopSave(c, cache, "consent", g, 10*time.Minute)
		if cookie == "" {
			deny(c)
			return
		}
		http.SetCookie(c.Writer, &http.Cookie{Name: shopCookie, Value: cookie, Path: "/", Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode, MaxAge: 600})
		c.Redirect(302, "/api/v1/auth/platform/start")
	})
	// 用户在统一登录或开通确认页取消，尚未签发本地登录令牌。
	base.POST("/cancel", func(c *gin.Context) {
		cookie, _ := c.Cookie(shopCookie)
		if c.ContentType() != "application/json" {
			deny(c)
			return
		}
		g, ok := shopRead(c, cache, "consent", cookie, true)
		if !ok {
			response.Success(c, gin.H{"redirect": ""})
			return
		}
		http.SetCookie(c.Writer, &http.Cookie{Name: shopCookie, Path: "/", Secure: true, HttpOnly: true, MaxAge: -1})
		q := url.Values{"state": {g.Request.State}, "error": {"access_denied"}}
		response.Success(c, gin.H{"redirect": g.Request.Redirect + "?" + q.Encode()})
	})
	base.GET("/consent", jwt, guard, func(c *gin.Context) {
		cookie, _ := c.Cookie(shopCookie)
		g, ok := shopRead(c, cache, "consent", cookie, false)
		if !ok {
			response.Success(c, gin.H{"pending": false})
			return
		}
		response.Success(c, gin.H{"pending": true, "store": g.Request.Store, "client": g.Request.Client, "csrf": platformDigest(cookie)})
	})
	base.POST("/consent", jwt, guard, audit, func(c *gin.Context) {
		cookie, _ := c.Cookie(shopCookie)
		var in struct {
			Approve bool   `json:"approve"`
			CSRF    string `json:"csrf"`
		}
		if !openPlatformBody(c, &in) {
			return
		}
		subject, ok := requireAuth(c)
		if !ok {
			return
		}
		family := c.GetString(middleware.ContextKeySessionID)
		if in.CSRF != platformDigest(cookie) || !hub.platform.ActiveUCSession(c.Request.Context(), subject.UserID, family) {
			deny(c)
			return
		}
		g, ok := shopRead(c, cache, "consent", cookie, true)
		if !ok {
			deny(c)
			return
		}
		http.SetCookie(c.Writer, &http.Cookie{Name: shopCookie, Path: "/", Secure: true, HttpOnly: true, MaxAge: -1})
		g.Owner = subject.UserID
		g.Session = family
		q := url.Values{"state": {g.Request.State}}
		if in.Approve {
			code := shopSave(c, cache, "code", g, time.Minute)
			if code == "" {
				deny(c)
				return
			}
			q.Set("code", code)
		} else {
			q.Set("error", "access_denied")
		}
		response.Success(c, gin.H{"redirect": g.Request.Redirect + "?" + q.Encode()})
	})
	base.POST("/token", func(c *gin.Context) {
		if !shopSecret(c) {
			deny(c)
			return
		}
		var in struct {
			Code     string `json:"code"`
			Verifier string `json:"code_verifier"`
			Redirect string `json:"redirect_uri"`
		}
		if !openPlatformBody(c, &in) {
			return
		}
		g, ok := shopRead(c, cache, "code", in.Code, true)
		if !ok || in.Redirect != g.Request.Redirect || len(in.Verifier) != 43 || platformDigest(in.Verifier) != g.Request.Challenge || !hub.platform.ActiveUCSession(c.Request.Context(), g.Owner, g.Session) {
			deny(c)
			return
		}
		token := shopSave(c, cache, "access", g, time.Hour)
		if token == "" {
			deny(c)
			return
		}
		response.Success(c, gin.H{"access_token": token, "expires_in": 3600, "owner_id": g.Owner})
	})
	auth := func(c *gin.Context) {
		raw, ok := strings.CutPrefix(c.GetHeader("Authorization"), "Bearer ")
		if !ok {
			deny(c)
			return
		}
		grant, ok := shopRead(c, cache, "access", raw, false)
		if !ok || !hub.platform.ActiveUCSession(c.Request.Context(), grant.Owner, grant.Session) {
			deny(c)
			return
		}
		c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: grant.Owner})
		c.Set(string(middleware.ContextKeyUserRole), service.RoleUser)
		c.Next()
	}
	base.POST("/revoke", func(c *gin.Context) {
		raw, ok := strings.CutPrefix(c.GetHeader("Authorization"), "Bearer ")
		if !ok || len(raw) != 43 || cache.Del(c.Request.Context(), "shop:access:"+platformDigest(raw)).Err() != nil {
			deny(c)
			return
		}
		response.Success(c, gin.H{"revoked": true})
	})
	owner := base.Group("", auth, guard, audit)
	owner.GET("/me", func(c *gin.Context) {
		s, ok := requireAuth(c)
		if ok {
			response.Success(c, gin.H{"owner_id": s.UserID})
		}
	})
	owner.GET("/applications", hub.applications(false))
	owner.POST("/applications", hub.applications(false))
	apps := owner.Group("/applications/:app_id")
	access := hub.panelApplication(false)
	hub.registerApplication(apps, access, false)
	apps.GET("/inference-groups", access("app:read", hub.allowedGroups))
	apps.PUT("/inference-group", access("app:read", hub.bindGroup))
	apps.GET("/keys", access("app:read", hub.keys))
	apps.POST("/keys", access("app:read", hub.keys))
	apps.DELETE("/keys/:key_id", access("app:read", hub.revokeKey))
	apps.GET("/eligible-users", access("merchants:manage", func(c *gin.Context, a service.OpenPlatformApplication) {
		rows, err := hub.platform.EligibleMerchants(c.Request.Context(), a.ID, openPlatformCursor(c, "after"))
		openPlatformResult(c, rows, err)
	}))
}
