// 版权所有 (c) 2026 WorkMesh。保留所有权利。
package handler

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const platformOrigin = "https://platform.zoomtk.com"
const platformIssuer = platformOrigin + "/oauth"
const platformAPI = platformOrigin + "/openapi/v2"
const platformCallback = "https://ai.zoomtk.com/auth/platform/callback"
const platformCookie = "__Host-zoomtk-platform"

func platformConfig() config.OIDCConnectConfig {
	return config.OIDCConnectConfig{ClientID: "sub2api", IssuerURL: platformIssuer, AuthorizeURL: platformAPI + "/authorize", TokenURL: platformAPI + "/token", JWKSURL: platformAPI + "/jwks", TokenAuthMethod: "none", AllowedSigningAlgs: "RS256", Scopes: "openid profile"}
}

type platformSession struct{ Verifier, Nonce string }

func platformRandom() string {
	var buf [32]byte
	rand.Read(buf[:])
	return base64.RawURLEncoding.EncodeToString(buf[:])
}
func platformDigest(s string) string {
	hash := sha256.Sum256([]byte(s))
	return base64.RawURLEncoding.EncodeToString(hash[:])
}
func platformSessionKey(cookie, state string) string {
	return "auth:portal:" + platformDigest(cookie+":"+state)
}
func setPlatformCookie(c *gin.Context, value string, ttl int) {
	http.SetCookie(c.Writer, &http.Cookie{Name: platformCookie, Value: value, Path: "/", MaxAge: ttl, Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode})
}

// PlatformStart 绑定一次性浏览器会话，验证器只保存在服务端。
func (h *AuthHandler) PlatformStart(cache *redis.Client) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		cookie, state := platformRandom(), platformRandom()
		session := platformSession{platformRandom(), platformRandom()}
		data, _ := json.Marshal(session)
		target, err := buildOIDCAuthorizeURL(platformConfig(), state, session.Nonce, platformDigest(session.Verifier), platformCallback)
		if err != nil || cache == nil || !cache.SetNX(c.Request.Context(), platformSessionKey(cookie, state), data, 10*time.Minute).Val() {
			response.InternalError(c, "平台登录暂不可用")
			return
		}
		setPlatformCookie(c, cookie, 600)
		c.Redirect(http.StatusFound, target)
	}
}
func platformSubject(sub string) (int64, string, bool) {
	raw, external, ok := strings.Cut(sub, ":")
	id, err := strconv.ParseInt(raw, 10, 64)
	return id, external, ok && err == nil && id > 0 && strconv.FormatInt(id, 10) == raw && service.IsPortalPersonalAccount(external)
}

// PlatformComplete 只登录已开通且匹配的账号，不允许邮箱匹配或第三方开户。
func (h *AuthHandler) PlatformComplete(cache *redis.Client) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		var in struct {
			State string `json:"state" binding:"required,len=43"`
			Code  string `json:"code" binding:"required,len=43"`
		}
		cookie, err := c.Cookie(platformCookie)
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 2048)
		fail := func() { response.BadRequest(c, "平台登录已失效或账号不可用，请重新登录") }
		if err != nil || len(cookie) != 43 || cache == nil || c.ShouldBindJSON(&in) != nil {
			fail()
			return
		}
		ctx := c.Request.Context()
		data, err := cache.GetDel(ctx, platformSessionKey(cookie, in.State)).Bytes()
		var session platformSession
		if err != nil || json.Unmarshal(data, &session) != nil || session.Nonce == "" || session.Verifier == "" {
			fail()
			return
		}
		setPlatformCookie(c, "", -1)
		cfg := platformConfig()
		tokens, err := oidcExchangeCode(ctx, cfg, in.Code, platformCallback, session.Verifier)
		if err != nil || tokens.IDToken == "" {
			fail()
			return
		}
		claims, err := oidcParseAndValidateIDToken(ctx, cfg, tokens.IDToken, session.Nonce)
		if err != nil || claims.ExpiresAt == nil || claims.IssuedAt == nil || claims.IssuedAt.Time.After(time.Now().Add(30*time.Second)) {
			fail()
			return
		}
		if claims.ExpiresAt.Time.Sub(claims.IssuedAt.Time) > 5*time.Minute {
			fail()
			return
		}
		if unifiedEnabled() {
			if !beginUCenter(c, cache, claims.Subject) {
				fail()
			}
			return
		}
		id, external, ok := platformSubject(claims.Subject)
		if !ok {
			fail()
			return
		}
		user, err := h.userService.GetByID(ctx, id)
		if err != nil || user == nil || user.ID != id || user.ExternalID != external || user.Role != "user" || !user.IsActive() {
			fail()
			return
		}
		h.finishMemberLogin(c, user)
	}
}
