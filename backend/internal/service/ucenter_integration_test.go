//go:build integration

// Copyright (c) 2026 WorkMesh. 保留所有权利。
package service_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/handler"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/alicebob/miniredis/v2"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
)

func testUCenterPreprovision(t *testing.T, ctx context.Context, db *dbent.Client, hub *service.OpenPlatform) {
	identity := service.UCenterIdentity{UID: "1000000000009", Account: uuid.NewString(), Number: "0123456799", External: "workmesh:test:personal:workmesh:user:49"}
	direct := identity
	direct.External = ""
	_, err := hub.ReserveIdentity(ctx, direct, "")
	require.ErrorIs(t, err, service.ErrIdentityPending)
	create := func(ctx context.Context, external string) (*service.User, error) {
		user, err := dbent.TxFromContext(ctx).Client().User.Create().SetExternalID(external).SetEmail(uuid.NewString() + "@example.com").SetPasswordHash("test").SetBalance(35).Save(ctx)
		if err != nil {
			return nil, err
		}
		return &service.User{ID: user.ID}, nil
	}
	var wg sync.WaitGroup
	results := make([]int64, 8)
	failures := make([]error, len(results))
	for index := range results {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			results[index], failures[index] = hub.PreprovisionIdentity(ctx, identity, create)
		}(index)
	}
	wg.Wait()
	id := results[0]
	require.Positive(t, id)
	for index, result := range results {
		require.NoError(t, failures[index])
		require.Equal(t, id, result)
	}
	_, err = db.ExecContext(ctx, "UPDATE ucenter_user_links SET accepted_at='2000-01-01T00:00:00Z' WHERE global_uid=$1", identity.UID)
	require.NoError(t, err)
	created, err := db.User.Get(ctx, id)
	require.NoError(t, err)
	require.NotEqual(t, service.StatusActive, created.Status)
	require.Error(t, hub.CheckPortalOwner(ctx, id, identity.External))
	linkedID, _, err := hub.LinkedPersonalAccount(ctx, identity.External)
	require.NoError(t, err)
	require.Zero(t, linkedID)
	wrong := direct
	wrong.Account = uuid.NewString()
	_, err = hub.ReserveIdentity(ctx, wrong, "")
	require.ErrorIs(t, err, service.ErrIdentityConflict)
	gateway, err := hub.ReserveIdentity(ctx, identity, "")
	require.NoError(t, err)
	independent, err := hub.ReserveIdentity(ctx, direct, "")
	require.NoError(t, err)
	require.False(t, gateway.Retry)
	require.Greater(t, gateway.Accepted.Year(), 2000)
	require.True(t, independent.Retry)
	require.Equal(t, gateway.Operation, independent.Operation)
	require.Equal(t, gateway.Accepted, independent.Accepted)
	require.Equal(t, id, gateway.User)
	require.Equal(t, id, independent.User)
	receipt := uuid.NewString()
	require.NoError(t, hub.ActivateIdentity(ctx, direct, independent, receipt))
	again, err := hub.ReserveIdentity(ctx, identity, strconv.FormatInt(id, 10))
	require.NoError(t, err)
	require.Equal(t, id, again.User)
	require.NoError(t, hub.ActivateIdentity(ctx, identity, again, receipt))
	require.NoError(t, hub.CheckPortalOwner(ctx, id, identity.External))
	activated, err := db.User.Get(ctx, id)
	require.NoError(t, err)
	require.Equal(t, float64(35), activated.Balance)
}

func testUCenterGrant(t *testing.T, ctx context.Context, db *dbent.Client, hub *service.OpenPlatform, owner int64) {
	identity := service.UCenterIdentity{UID: "1000000000002", Account: uuid.NewString(), Number: "0123456789", External: "workmesh:test:personal:workmesh:user:42", Remote: owner}
	wrong := identity
	wrong.Remote = 0
	_, err := hub.ReserveIdentity(ctx, wrong, "")
	require.ErrorIs(t, err, service.ErrIdentityConflict)
	wrong.Remote = owner + 1
	_, err = hub.ReserveIdentity(ctx, wrong, "")
	require.ErrorIs(t, err, service.ErrIdentityConflict)
	link, err := hub.ReserveIdentity(ctx, identity, "")
	require.NoError(t, err)
	require.Equal(t, owner, link.User)
	id, _, err := hub.LinkedPersonalAccount(ctx, identity.External)
	require.NoError(t, err)
	require.Zero(t, id)
	retry, err := hub.ReserveIdentity(ctx, identity, "")
	require.NoError(t, err)
	require.True(t, retry.Retry)
	require.Equal(t, link.Operation, retry.Operation)
	require.NoError(t, hub.RenewPending(ctx, &retry))
	require.Error(t, hub.ActivateIdentity(ctx, identity, link, uuid.NewString()))
	require.NoError(t, hub.ActivateIdentity(ctx, identity, retry, uuid.NewString()))
	id, _, err = hub.LinkedPersonalAccount(ctx, identity.External)
	require.NoError(t, err)
	require.Equal(t, owner, id)
	_, err = hub.ReserveIdentity(ctx, identity, "")
	require.ErrorIs(t, err, service.ErrIdentityConflict)
	other := service.UCenterIdentity{UID: "1000000000003", Account: uuid.NewString(), Number: "0123456790", External: "workmesh:test:personal:workmesh:user:43"}
	create := func(ctx context.Context, external string) (*service.User, error) {
		u, e := dbent.TxFromContext(ctx).Client().User.Create().SetEmail(uuid.NewString() + "@example.com").SetExternalID(external).SetPasswordHash("test").Save(ctx)
		require.NoError(t, e)
		return &service.User{ID: u.ID}, nil
	}
	first, err := hub.ReserveAuthorizedIdentity(ctx, other, "", create)
	fresh := first.User
	require.NoError(t, err)
	same, err := hub.ReserveIdentity(ctx, other, "")
	require.NoError(t, err)
	require.Equal(t, fresh, same.User)
	grant, sid := uuid.NewString(), uuid.NewString()
	family, err := hub.BeginUCSession(ctx, owner, grant, sid)
	require.NoError(t, err)
	require.True(t, hub.ActiveUCSession(ctx, owner, family))
	require.False(t, hub.ActiveUCSession(ctx, fresh, family))
	t.Setenv("SUB2API_UCENTER_ENABLED", "1")
	t.Setenv("ZOOMTK_SHOP_CLIENT", "mall")
	secret := strings.Repeat("x", 32)
	t.Setenv("ZOOMTK_SHOP_SECRET", secret)
	callback := "https://mall.example.test/mcp/ai-assistant/oauth/callback"
	t.Setenv("ZOOMTK_SHOP_CALLBACK", callback)
	cache := redis.NewClient(&redis.Options{Addr: miniredis.RunT(t).Addr()})
	defer cache.Close()
	pass := func(c *gin.Context) { c.Next() }
	login := func(c *gin.Context) {
		c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: owner})
		c.Set(middleware.ContextKeySessionID, family)
		c.Next()
	}
	router := gin.New()
	v1 := router.Group("/api/v1")
	payment := handler.NewPaymentHandler(service.NewPaymentService(db, nil, nil, nil, nil, nil, nil, nil, nil), nil)
	payment.RegisterOpenPlatform(v1, pass, pass, pass, pass, pass, pass, pass, pass)
	payment.RegisterShopOAuth(v1, cache, login, pass, pass, pass)
	var cookie *http.Cookie
	call := func(method, path string, body any, status int, access string) map[string]any {
		raw, _ := json.Marshal(body)
		req := httptest.NewRequest(method, "/api/v1/open-platform/oauth/"+path, bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		if cookie != nil {
			req.AddCookie(cookie)
		}
		if access != "" {
			req.Header.Set("Authorization", "Bearer "+access)
		} else {
			req.SetBasicAuth("mall", secret)
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		require.Equal(t, status, w.Code, w.Body.String())
		if status == 302 {
			cookie = w.Result().Cookies()[0]
			require.True(t, cookie.HttpOnly && cookie.Secure)
			return nil
		}
		if status != 200 {
			return nil
		}
		var res struct{ Data map[string]any }
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &res))
		return res.Data
	}
	verifier := strings.Repeat("a", 43)
	digest := sha256.Sum256([]byte(verifier))
	body := map[string]string{"client_id": "mall", "redirect_uri": callback + "?bad", "store": "demo", "code_challenge": base64.RawURLEncoding.EncodeToString(digest[:]), "state": strings.Repeat("b", 43)}
	call("POST", "requests", body, 400, "")
	body["redirect_uri"] = callback
	cancelID := call("POST", "requests", body, 200, "")["request"].(string)
	call("GET", "authorize?request="+cancelID, nil, 302, "")
	cancelled := call("POST", "cancel", map[string]string{}, 200, "")
	require.Contains(t, cancelled["redirect"], "error=access_denied")
	require.Empty(t, call("POST", "cancel", map[string]string{}, 200, "")["redirect"])
	exchange := func(approve bool) map[string]string {
		req := call("POST", "requests", body, 200, "")["request"].(string)
		call("GET", "authorize?request="+req, nil, 302, "")
		call("GET", "authorize?request="+req, nil, 401, "")
		consent := call("GET", "consent", nil, 200, "")
		target := call("POST", "consent", map[string]any{"approve": approve, "csrf": consent["csrf"]}, 200, "")["redirect"].(string)
		u, e := url.Parse(target)
		require.NoError(t, e)
		require.Equal(t, body["state"], u.Query().Get("state"))
		if !approve {
			require.Equal(t, "access_denied", u.Query().Get("error"))
			require.Empty(t, u.Query().Get("code"))
			return nil
		}
		return map[string]string{"redirect_uri": callback, "code": u.Query().Get("code"), "code_verifier": verifier}
	}
	exchange(false)
	bad := exchange(true)
	bad["code_verifier"] = strings.Repeat("c", 43)
	call("POST", "token", bad, 401, "")
	valid := exchange(true)
	token := call("POST", "token", valid, 200, "")["access_token"].(string)
	call("POST", "token", valid, 401, "")
	call("GET", "me", nil, 200, token)
	// 商城令牌仅有当前用户的应用权限，不能跨所有者读写，不能访问审批接口。
	own, err := hub.CreateApplication(ctx, service.OpenPlatformApplicationInput{OwnerID: owner, Name: "商城授权", Mode: "shared"}, true)
	require.NoError(t, err)
	ownPath := "applications/" + strconv.FormatInt(own.ID, 10)
	require.Equal(t, float64(owner), call("GET", ownPath+"/app", nil, 200, token)["owner_id"])
	call("PATCH", ownPath, map[string]string{"status": "active"}, 404, token)
	stranger, err := db.User.Create().SetEmail(uuid.NewString() + "@example.com").SetPasswordHash("fixture").Save(ctx)
	require.NoError(t, err)
	foreign, err := hub.CreateApplication(ctx, service.OpenPlatformApplicationInput{OwnerID: stranger.ID, Name: "其他店主", Mode: "shared"}, true)
	require.NoError(t, err)
	foreignPath := "applications/" + strconv.FormatInt(foreign.ID, 10)
	call("GET", foreignPath+"/app", nil, 404, token)
	call("POST", foreignPath+"/keys", map[string]any{"name": "测试", "scopes": []string{"app:read"}}, 404, token)
	call("POST", "revoke", nil, 200, token)
	call("GET", "me", nil, 401, token)
	token = call("POST", "token", exchange(true), 200, "")["access_token"].(string)
	second, err := hub.BeginUCSession(ctx, owner, grant, uuid.NewString())
	require.NoError(t, err)
	require.NoError(t, hub.RevokeUCOrigin(ctx, "session.revoked", sid))
	call("GET", "me", nil, 401, token)
	require.True(t, hub.ActiveUCSession(ctx, owner, second))
	require.NoError(t, hub.RevokeUCOrigin(ctx, "grant.revoked", grant))
	require.False(t, hub.ActiveUCSession(ctx, owner, second))
}
