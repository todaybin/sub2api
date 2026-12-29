// 版权所有 (c) 2026 WorkMesh。保留所有权利。
package handler

import (
	"github.com/alicebob/miniredis/v2"
	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestPortalExistingPersonalSubject(t *testing.T) {
	id, ext, ok := platformSubject("7:workmesh:main:personal:workmesh:user:3")
	require.True(t, ok)
	require.EqualValues(t, 7, id)
	require.Equal(t, "workmesh:main:personal:workmesh:user:3", ext)
	for _, bad := range []string{"0:" + ext, "7:workmesh:main:enterprise:workmesh:user:3", "7:workmesh:main:personal:shop:user:3", "7:abc", "7:" + ext + ":1"} {
		_, _, ok := platformSubject(bad)
		require.False(t, ok)
	}
}
func TestPortalRegistrationAndSSO(t *testing.T) {
	h := &AuthHandler{}
	srv := miniredis.RunT(t)
	redisClient := redis.NewClient(&redis.Options{Addr: srv.Addr()})
	defer redisClient.Close()
	router := gin.New()
	router.POST("/register", h.Register)
	router.GET("/start", h.PlatformStart(redisClient))
	router.POST("/complete", h.PlatformComplete(redisClient))
	router.POST("/bridge", openPlatformHandler{}.portalApplications)
	for _, path := range []string{"/bridge", "/register"} {
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest("POST", path, nil))
		require.Equal(t, 403, w.Code)
	}
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest("GET", "/start", nil))
	require.Equal(t, 302, w.Code)
	cookie := w.Result().Cookies()[0]
	require.True(t, cookie.HttpOnly && cookie.Secure && cookie.SameSite == http.SameSiteLaxMode)
	u, e := url.Parse(w.Header().Get("Location"))
	require.NoError(t, e)
	const issuer = "https://platform.zoomtk.com/oauth"
	const api = "https://platform.zoomtk.com/openapi/v2"
	cfg := platformConfig()
	require.Equal(t, issuer, cfg.IssuerURL)
	require.Equal(t, api+"/token", cfg.TokenURL)
	require.Equal(t, api+"/jwks", cfg.JWKSURL)
	require.Equal(t, api+"/authorize", u.Scheme+"://"+u.Host+u.Path)
	q := u.Query()
	require.Equal(t, "S256", q.Get("code_challenge_method"))
	require.Equal(t, platformCallback, q.Get("redirect_uri"))
	require.Equal(t, "sub2api", q.Get("client_id"))
	require.True(t, srv.Exists(platformSessionKey(cookie.Value, q.Get("state"))))
	req := httptest.NewRequest("POST", "/complete", strings.NewReader(`{"code":"`+platformRandom()+`","state":"`+q.Get("state")+`"}`))
	req.AddCookie(&http.Cookie{Name: platformCookie, Value: platformRandom()})
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)
	require.Equal(t, 400, w.Code)
	require.True(t, srv.Exists(platformSessionKey(cookie.Value, q.Get("state"))))
}
