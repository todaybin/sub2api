// 版权所有 (c) 2026 WorkMesh。保留所有权利。
package handler

import (
	"context"
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

const ucIssuer = "https://ucenter.zoomtk.com"
const ucCallback = "https://ai.zoomtk.com/auth/ucenter/callback"
const ucCookie = "__Host-ai-ucenter"

var errMissingClaim = errors.New("中心尚无关联回执")
var errUC = errors.New("统一身份验证未完成")

func unifiedEnabled() bool { return os.Getenv("SUB2API_UCENTER_ENABLED") == "1" }
func ucID() string         { return os.Getenv("SUB2API_UCENTER_APPID") }
func ucConfig() config.OIDCConnectConfig {
	return config.OIDCConnectConfig{ClientID: ucID(), IssuerURL: ucIssuer, AuthorizeURL: ucIssuer + "/oauth/authorize", JWKSURL: ucIssuer + "/oauth/jwks", AllowedSigningAlgs: "RS256", Scopes: "openid member.link"}
}

type ucFlow struct {
	Identity        service.UCenterIdentity
	Direct, OPC     bool
	Verifier, Nonce string
}

func parseUCSubject(sub string) (service.UCenterIdentity, bool) {
	parts := strings.SplitN(sub, ":", 4)
	if len(parts) != 4 || parts[0] != "uc2" || !service.IsPortalPersonalAccount(parts[3]) {
		return service.UCenterIdentity{}, false
	}
	uid, e := strconv.ParseInt(parts[1], 10, 64)
	id, err := strconv.ParseInt(parts[2], 10, 64)
	return service.UCenterIdentity{UID: parts[1], Remote: id, External: parts[3]}, e == nil && uid > 0 && strconv.FormatInt(uid, 10) == parts[1] && err == nil && id >= 0 && strconv.FormatInt(id, 10) == parts[2]
}
func beginUCenter(c *gin.Context, cache *redis.Client, sub string) bool {
	identity, ok := parseUCSubject(sub)
	if !ok {
		return false
	}
	target, err := startUCenterFlow(c, cache, identity, false)
	if err != nil {
		return false
	}
	response.Success(c, gin.H{"ucenter_url": target})
	return true
}

// UCenterStart 允许模型站直接使用同一中心完成授权。开关只控制直接入口。
func (h *Handlers) UCenterStart(cache *redis.Client) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		if !unifiedEnabled() || os.Getenv("SUB2API_UCENTER_DIRECT_ENABLED") != "1" {
			c.Status(http.StatusNotFound)
			return
		}
		target, err := startUCenterFlow(c, cache, service.UCenterIdentity{}, true)
		if err != nil {
			response.InternalError(c, "统一账号登录暂不可用")
			return
		}
		c.Redirect(http.StatusFound, target)
	}
}

func startUCenterFlow(c *gin.Context, cache *redis.Client, identity service.UCenterIdentity, direct bool) (string, error) {
	if cache == nil || ucID() == "" || (os.Getenv("SUB2API_UCENTER_SECRET") == "" && os.Getenv("SUB2API_UCENTER_SECRET_FILE") == "") || os.Getenv("SUB2API_UCENTER_KEY_FILE") == "" {
		return "", errUC
	}
	state, cookie := platformRandom(), platformRandom()
	// 标识只决定关联后的固定返回页面。授权状态仍绑定浏览器 Cookie，并由服务端一次性核销。
	platformLink := direct && c.Query("source") == "platform"
	if platformLink {
		state = "pl_link_" + state[8:]
	}
	f := ucFlow{Identity: identity, Verifier: platformRandom(), Nonce: platformRandom(), Direct: direct, OPC: platformLink || (direct && c.Query("source") == "opc")}
	target, e := buildOIDCAuthorizeURL(ucConfig(), state, f.Nonce, platformDigest(f.Verifier), ucCallback)
	if e != nil {
		return "", e
	}
	u, e := url.Parse(target)
	if e != nil {
		return "", e
	}
	q := u.Query()
	q.Set("login_ui", "hosted")
	u.RawQuery = q.Encode()
	data, e := json.Marshal(f)
	if e != nil {
		return "", e
	}
	if !cache.SetNX(c.Request.Context(), "uc:flow:"+platformDigest(cookie+":"+state), data, 10*time.Minute).Val() {
		return "", errUC
	}
	http.SetCookie(c.Writer, &http.Cookie{Name: ucCookie, Value: cookie, Path: "/", HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode, MaxAge: 600})
	return u.String(), nil
}

func ucHash(v string) string { h := sha256.Sum256([]byte(v)); return hex.EncodeToString(h[:]) }
func ucPrivateKey() (*rsa.PrivateKey, error) {
	keyFile, e := os.ReadFile(os.Getenv("SUB2API_UCENTER_KEY_FILE"))
	if e != nil {
		return nil, errUC
	}
	block, _ := pem.Decode(keyFile)
	if block == nil {
		return nil, errUC
	}
	key, e := x509.ParsePKCS1PrivateKey(block.Bytes)
	if e != nil {
		v, err := x509.ParsePKCS8PrivateKey(block.Bytes)
		if err != nil {
			return nil, errUC
		}
		key, _ = v.(*rsa.PrivateKey)
	}
	if key == nil || key.N.BitLen() < 2048 {
		return nil, errUC
	}
	return key, nil
}

func ucBusinessSecret() (string, error) {
	path := os.Getenv("SUB2API_UCENTER_SECRET_FILE")
	if path == "" {
		if v := os.Getenv("SUB2API_UCENTER_SECRET"); v != "" {
			return v, nil
		}
		return "", errUC
	}
	key, err := ucPrivateKey()
	if err != nil {
		return "", errUC
	}
	ciphertext, err := os.ReadFile(path)
	if err != nil || len(ciphertext) != key.Size() {
		return "", errUC
	}
	plain, err := rsa.DecryptOAEP(sha256.New(), nil, key, ciphertext, nil)
	if err != nil || len(plain) != 43 {
		return "", errUC
	}
	return string(plain), nil
}
func ucSign(path, method, access, proof, op string, form url.Values) error {
	key, e := ucPrivateKey()
	if e != nil {
		return errUC
	}
	form.Set("timestamp", strconv.FormatInt(time.Now().Unix(), 10))
	form.Set("nonce", uuid.NewString())
	canonical := strings.Join([]string{"UCENTER-PARAMETERS", ucIssuer, ucID(), method, path, ucHash(access), ucHash(proof), ucHash(""), ucHash(op), strings.ReplaceAll(form.Encode(), "+", "%20")}, "\n")
	digest := sha256.Sum256([]byte(canonical))
	signature, e := rsa.SignPKCS1v15(nil, key, crypto.SHA256, digest[:])
	if e != nil {
		return e
	}
	form.Set("sign", base64.RawURLEncoding.EncodeToString(signature))
	return nil
}
func ucRequest(ctx context.Context, method, path, access, proof, op string, form url.Values, out any) error {
	if access != "" {
		if err := ucSign(path, method, access, proof, op, form); err != nil {
			return err
		}
	}
	target, body := ucIssuer+path, form.Encode()
	if method == "GET" {
		target += "?" + body
		body = ""
	}
	req, e := http.NewRequestWithContext(ctx, method, target, strings.NewReader(body))
	if e != nil {
		return e
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if access != "" {
		req.Header.Set("Authorization", "Bearer "+access)
	}
	if proof != "" {
		req.Header.Set("UCenter-Member-Token", proof)
	}
	if op != "" {
		req.Header.Set("Idempotency-Key", op)
	}
	client := http.Client{Timeout: 8 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, e := client.Do(req)
	if e != nil {
		return errUC
	}
	defer res.Body.Close()
	if res.StatusCode == 404 && method == "GET" && strings.HasPrefix(path, "/ucenter/api/v1/members/claims/") {
		var failure struct{ Details struct{ ErrCode string } }
		if json.NewDecoder(io.LimitReader(res.Body, 4096)).Decode(&failure) == nil && failure.Details.ErrCode == "CLAIM_NOT_FOUND" {
			return errMissingClaim
		}
	}
	if res.StatusCode == 409 && path == "/ucenter/api/v1/members/station-link/resolve" {
		return service.ErrIdentityConflict
	}
	if res.StatusCode != 200 {
		return errUC
	}
	return json.NewDecoder(io.LimitReader(res.Body, 65536)).Decode(out)
}
func ucToken(ctx context.Context, form url.Values) (oidcTokenResponse, error) {
	var token oidcTokenResponse
	form.Set("appid", ucID())
	secret, e := ucBusinessSecret()
	if e != nil {
		return token, e
	}
	form.Set("secret", secret)
	err := ucRequest(ctx, "POST", "/oauth/token", "", "", "", form, &token)
	if err != nil || token.AccessToken == "" {
		return token, errUC
	}
	return token, nil
}

type ucMember struct {
	UID       string `json:"global_uid"`
	Account   string `json:"account_id"`
	Number    string `json:"account_no"`
	External  string `json:"external_member_id"`
	Status    string `json:"status"`
	Link      string `json:"link_id"`
	Operation string `json:"operation_id"`
}
type ucEnvelope struct {
	Code int
	Data ucMember
}

func validUCUUID(s string) bool {
	v, e := uuid.Parse(s)
	return e == nil && v != uuid.Nil && v.String() == s
}
func ucLookup(ctx context.Context, token, subject string, i service.UCenterIdentity) (ucMember, error) {
	var info struct {
		Sub string
		UID string `json:"global_uid"`
	}
	var out ucEnvelope
	if ucRequest(ctx, "GET", "/oauth/userinfo", token, "", "", url.Values{}, &info) != nil || info.Sub != subject || info.UID != i.UID {
		return out.Data, errUC
	}
	if ucRequest(ctx, "GET", "/ucenter/api/v1/members/current", token, "", "", url.Values{}, &out) != nil || out.Code != 200 {
		return out.Data, errUC
	}
	m := out.Data
	if m.UID != i.UID || !validUCUUID(m.Account) || m.Number != i.Number || !((m.Status == "linked" && m.External != "" && validUCUUID(m.Link)) || (m.Status == "not_linked" && m.External == "" && m.Link == "")) {
		return m, errUC
	}
	return m, nil
}
func ucBind(ctx context.Context, p *service.OpenPlatform, token, subject string, i service.UCenterIdentity, reserved *service.UCenterLink) (string, error) {
	app, e := ucToken(ctx, url.Values{"grant_type": {"client_credentials"}, "scope": {"member.link.write"}})
	if e != nil {
		return "", e
	}
	if reserved.Retry {
		var receipt ucEnvelope
		e = ucRequest(ctx, "GET", "/ucenter/api/v1/members/claims/"+reserved.Operation, app.AccessToken, "", "", url.Values{}, &receipt)
		// 已确认的回执还必须与当前有效关联一致，关联被撤销后不可据旧回执恢复。
		if e == nil && receipt.Code == 200 && validReceipt(receipt.Data, i, *reserved) {
			current, e := ucLookup(ctx, token, subject, i)
			if e == nil && current.Account == i.Account && current.External == receipt.Data.External && current.Link == receipt.Data.Link {
				return current.Link, nil
			}
		}
		if !errors.Is(e, errMissingClaim) {
			return "", errUC
		}
		if time.Since(reserved.Accepted) > 4*time.Minute {
			if e = p.RenewPending(ctx, reserved); e != nil {
				return "", e
			}
		}
	}
	l := *reserved
	local := strconv.FormatInt(l.User, 10)
	input := map[string]any{"global_uid": i.UID, "external_member_id": local, "local_auth_event_id": l.Operation, "verified_at": l.Accepted.UTC(), "terms_version": "ai-member-v1", "accepted_at": l.Accepted.UTC()}
	body, _ := json.Marshal(input)
	var out ucEnvelope
	e = ucRequest(ctx, "POST", "/ucenter/api/v1/members/links", app.AccessToken, token, l.Operation, url.Values{"biz_content": {string(body)}}, &out)
	m := out.Data
	if e != nil || out.Code != 200 || !validReceipt(m, i, l) {
		return "", errUC
	}
	return m.Link, nil
}
func validReceipt(m ucMember, i service.UCenterIdentity, l service.UCenterLink) bool {
	return m.Operation == l.Operation && m.Status == "linked" && m.External == strconv.FormatInt(l.User, 10) && m.UID == i.UID && m.Account == i.Account && m.Number == i.Number && validUCUUID(m.Link)
}

func (h *Handlers) UCenterComplete(cache *redis.Client) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		fail := func() {
			response.BadRequest(c, "统一账号核验失败，请使用同一账号重新授权或核对历史关联")
		}
		var in struct {
			Code, State string
			Accepted    bool
		}
		cookie, err := c.Cookie(ucCookie)
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 2048)
		if !unifiedEnabled() || cache == nil || err != nil || len(cookie) != 43 || c.ShouldBindJSON(&in) != nil || len(in.State) != 43 || len(in.Code) > 512 || len(in.Code) < 20 || !in.Accepted {
			fail()
			return
		}
		ctx := c.Request.Context()
		var f ucFlow
		data, e := cache.GetDel(ctx, "uc:flow:"+platformDigest(cookie+":"+in.State)).Bytes()
		if e != nil || json.Unmarshal(data, &f) != nil || f.Nonce == "" || (f.Direct && os.Getenv("SUB2API_UCENTER_DIRECT_ENABLED") != "1") {
			fail()
			return
		}
		http.SetCookie(c.Writer, &http.Cookie{Name: ucCookie, Path: "/", Secure: true, HttpOnly: true, MaxAge: -1})
		token, e := ucToken(ctx, url.Values{"grant_type": {"authorization_code"}, "redirect_uri": {ucCallback}, "code_verifier": {f.Verifier}, "code": {in.Code}})
		if e != nil {
			fail()
			return
		}
		cl, e := oidcParseAndValidateIDToken(ctx, ucConfig(), token.IDToken, f.Nonce)
		mode := os.Getenv("SUB2API_UCENTER_MODE")
		if e != nil || cl.IssuedAt == nil || cl.ExpiresAt == nil || cl.ExpiresAt.Sub(cl.IssuedAt.Time) > 5*time.Minute || cl.IssuedAt.Time.After(time.Now().Add(30*time.Second)) || len(cl.Audience) != 1 || !matchesUCenterFlow(f, cl.GlobalUID) || !validUCUUID(cl.Subject) || !validUCUUID(cl.UCGrant) || !validUCUUID(cl.UCSession) || len(cl.AccountNo) != 10 || (mode != "production" && mode != "test") || cl.UCMode != mode {
			fail()
			return
		}
		i := f.Identity
		i.UID, i.Number = cl.GlobalUID, cl.AccountNo
		member, e := ucLookup(ctx, token.AccessToken, cl.Subject, i)
		if e != nil {
			fail()
			return
		}
		// OIDC sub 按应用体系隔离。会员接口的 account_id 是中心账号编号。
		i.Account, i.Receipt = member.Account, member.Link
		p := h.Payment.Platform()
		var link service.UCenterLink
		if f.Direct && (member.External == "" || f.OPC) && os.Getenv("SUB2API_UCENTER_PREPROVISION") != "1" {
			i, e = resolveUCenterOwner(ctx, i)
			if e == nil && f.OPC && !service.IsPortalPersonalAccount(i.External) {
				e = service.ErrIdentityConflict
			}
			if e == nil {
				link, e = p.ReserveAuthorizedIdentity(ctx, i, member.External, h.Admin.Provisioning.CreatePersonalUser)
			}
		} else if f.Direct || os.Getenv("SUB2API_UCENTER_PREPROVISION") == "1" {
			link, e = p.ReserveIdentity(ctx, i, member.External)
		} else {
			link, e = p.ReserveAuthorizedIdentity(ctx, i, member.External, h.Admin.Provisioning.CreatePersonalUser)
		}
		if errors.Is(e, service.ErrIdentityConflict) {
			response.ErrorWithDetails(c, http.StatusConflict, "统一账号与原模型账号不一致，请联系平台核对", "UCENTER_IDENTITY_CONFLICT", nil)
			return
		}
		if errors.Is(e, service.ErrIdentityPending) {
			response.ErrorWithDetails(c, http.StatusConflict, "模型账号正在同步，请稍后重新授权", "UCENTER_ACCOUNT_PENDING", nil)
			return
		}
		if e != nil {
			fail()
			return
		}
		i.External = link.External
		if member.Status == "not_linked" {
			member.Link, e = ucBind(ctx, p, token.AccessToken, cl.Subject, i, &link)
			if e != nil {
				fail()
				return
			}
		}
		if (link.Link != "" && link.Link != member.Link) || p.ActivateIdentity(ctx, i, link, member.Link) != nil {
			fail()
			return
		}
		user, e := h.Auth.userService.GetByID(ctx, link.User)
		if e != nil || user == nil || !user.IsActive() || user.Role != service.RoleUser || user.ExternalID != i.External {
			fail()
			return
		}
		family, e := p.BeginUCSession(ctx, user.ID, cl.UCGrant, cl.UCSession)
		if e != nil {
			fail()
			return
		}
		c.Request = c.Request.WithContext(service.WithUCSession(ctx, family))
		h.Auth.finishMemberLogin(c, user)
	}
}

func matchesUCenterFlow(f ucFlow, uid string) bool {
	value, err := strconv.ParseInt(uid, 10, 64)
	return err == nil && value > 0 && strconv.FormatInt(value, 10) == uid && (f.Direct || f.Identity.UID == uid)
}

func (h *Handlers) UCenterRevoked(c *gin.Context) {
	if ucID() == "" || c.ContentType() != "application/jwt" {
		c.Status(400)
		return
	}
	ctx := c.Request.Context()
	raw, e := io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, 16384))
	if e != nil {
		c.Status(400)
		return
	}
	keys, e := oidcFetchJWKSet(ctx, ucIssuer+"/ucenter/api/v1/integration/apps/"+url.PathEscape(ucID())+"/jwks")
	if e != nil {
		c.Status(503)
		return
	}
	var cl struct {
		jwt.RegisteredClaims
		Kind string `json:"event_type"`
		Data struct {
			Grant   string `json:"grant_id"`
			Session string `json:"sid"`
		}
	}
	_, e = jwt.ParseWithClaims(string(raw), &cl, func(t *jwt.Token) (any, error) {
		kid, _ := t.Header["kid"].(string)
		if kid == "" || t.Header["typ"] != "ucenter-event+jwt" {
			return nil, errUC
		}
		return oidcFindPublicKey(keys, kid, "RS256")
	}, jwt.WithIssuer(ucIssuer), jwt.WithAudience(ucID()), jwt.WithValidMethods([]string{"RS256"}), jwt.WithExpirationRequired(), jwt.WithIssuedAt())
	if e != nil || len(cl.Audience) != 1 || !validUCUUID(cl.ID) || cl.IssuedAt == nil || cl.ExpiresAt.Sub(cl.IssuedAt.Time) > 3*time.Minute {
		c.Status(401)
		return
	}
	origin := cl.Data.Grant
	if cl.Kind == "session.revoked" {
		origin = cl.Data.Session
	} else if cl.Kind != "grant.revoked" {
		c.Status(400)
		return
	}
	if !validUCUUID(origin) {
		c.Status(400)
		return
	}
	if h.Payment.Platform().RevokeUCOrigin(ctx, cl.Kind, origin) != nil {
		c.Status(503)
		return
	}
	c.Status(200)
}

// 仅把中心核验过的会员编号送到固定服务端，查询失败不能按新用户开户。
func resolveUCenterOwner(ctx context.Context, i service.UCenterIdentity) (service.UCenterIdentity, error) {
	key := os.Getenv("ZOOMTK_SUB2API_INTROSPECTION_SECRET")
	if len(key) < 32 {
		return i, errUC
	}
	payload, _ := json.Marshal(map[string]string{"global_uid": i.UID, "account_no": i.Number})
	req, err := http.NewRequestWithContext(ctx, "POST", platformAPI+"/sub2api/identity", strings.NewReader(string(payload)))
	if err != nil {
		return i, errUC
	}
	req.Header.Set("X-Sub2API-Service", key)
	req.Header.Set("Content-Type", "application/json")
	res, err := introspectionClient.Do(req)
	if err != nil {
		return i, errUC
	}
	defer res.Body.Close()
	if res.StatusCode == 409 {
		return i, service.ErrIdentityConflict
	}
	var v struct {
		Status   string
		External string `json:"external_id"`
		Remote   int64  `json:"user_id"`
	}
	if res.StatusCode != 200 || json.NewDecoder(io.LimitReader(res.Body, 4096)).Decode(&v) != nil {
		return i, errUC
	}
	switch {
	case v.Status == "absent" && v.External == "" && v.Remote == 0:
		i.External = "ucenter:" + i.UID
	case v.Status == "verified" && service.IsPortalPersonalAccount(v.External) && v.Remote >= 0:
		i.External, i.Remote = v.External, v.Remote
	default:
		return i, service.ErrIdentityConflict
	}
	return i, nil
}
