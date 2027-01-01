// 版权所有 (c) 2026 WorkMesh。保留所有权利。
package handler

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/alicebob/miniredis/v2"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestUCenterSubjectAndConsent(t *testing.T) {
	ext := "workmesh:main:personal:workmesh:user:8"
	for _, bad := range []string{"uc2:0:9:" + ext, "uc2:012:0:" + ext, "uc2:10:-5:" + ext, "uc2:1:2:workmesh:main:enterprise:workmesh:user:8", "7:" + ext} {
		_, ok := parseUCSubject(bad)
		require.False(t, ok)
	}
	subject := "uc2:1000000000002:9:" + ext
	i, ok := parseUCSubject(subject)
	require.True(t, ok)
	require.EqualValues(t, 9, i.Remote)
	t.Setenv("SUB2API_UCENTER_APPID", "100002")
	t.Setenv("SUB2API_UCENTER_SECRET", "test-secret")
	t.Setenv("SUB2API_UCENTER_KEY_FILE", "fixture")
	cache := redis.NewClient(&redis.Options{Addr: miniredis.RunT(t).Addr()})
	defer cache.Close()
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("POST", "/", nil)
	require.True(t, beginUCenter(c, cache, subject))
	var body struct {
		Data struct {
			URL string `json:"ucenter_url"`
		}
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	u, e := url.Parse(body.Data.URL)
	require.NoError(t, e)
	q := u.Query()
	require.Equal(t, "ucenter.zoomtk.com", u.Host)
	require.Equal(t, "S256", q.Get("code_challenge_method"))
	require.Equal(t, ucCallback, q.Get("redirect_uri"))
	require.NotContains(t, body.Data.URL, "test-secret")
	require.NotContains(t, body.Data.URL, i.UID)
	cookie := w.Result().Cookies()[0]
	require.True(t, cookie.Secure && cookie.HttpOnly)
	data, err := cache.Get(c.Request.Context(), "uc:flow:"+platformDigest(cookie.Value+":"+q.Get("state"))).Bytes()
	require.NoError(t, err)
	var f ucFlow
	require.NoError(t, json.Unmarshal(data, &f))
	require.Equal(t, q.Get("nonce"), f.Nonce)
	require.Equal(t, q.Get("code_challenge"), platformDigest(f.Verifier))
	i.Account = uuid.NewString()
	i.Number = "0123456789"
	l := service.UCenterLink{Operation: uuid.NewString(), User: 9}
	m := ucMember{Link: uuid.NewString(), UID: i.UID, Number: i.Number, Account: i.Account, External: "9", Status: "linked", Operation: l.Operation}
	require.True(t, validReceipt(m, i, l))
	m.External = "8"
	require.False(t, validReceipt(m, i, l))
	m.External = "9"
	m.Account = uuid.NewString()
	require.False(t, validReceipt(m, i, l))
}

func TestUCenterDirectAuthorization(t *testing.T) {
	t.Setenv("SUB2API_UCENTER_ENABLED", "1")
	t.Setenv("SUB2API_UCENTER_APPID", "100002")
	t.Setenv("SUB2API_UCENTER_SECRET", "test-secret")
	t.Setenv("SUB2API_UCENTER_KEY_FILE", "fixture")
	t.Setenv("SUB2API_UCENTER_DIRECT_ENABLED", "0")
	cache := redis.NewClient(&redis.Options{Addr: miniredis.RunT(t).Addr()})
	defer cache.Close()
	router := gin.New()
	router.GET("/start", (&Handlers{}).UCenterStart(cache))
	call := func() *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest("GET", "/start", nil))
		return w
	}
	require.Equal(t, 404, call().Code)
	t.Setenv("SUB2API_UCENTER_DIRECT_ENABLED", "1")
	redirect := call()
	require.Equal(t, 302, redirect.Code)
	target, err := url.Parse(redirect.Header().Get("Location"))
	require.NoError(t, err)
	cookie := redirect.Result().Cookies()[0]
	raw, err := cache.Get(context.Background(), "uc:flow:"+platformDigest(cookie.Value+":"+target.Query().Get("state"))).Bytes()
	require.NoError(t, err)
	var flow ucFlow
	require.NoError(t, json.Unmarshal(raw, &flow))
	require.True(t, flow.Direct)
	require.False(t, flow.OPC)
	linked := httptest.NewRecorder()
	router.ServeHTTP(linked, httptest.NewRequest("GET", "/start?source=platform", nil))
	require.Equal(t, 302, linked.Code)
	u, err := url.Parse(linked.Header().Get("Location"))
	require.NoError(t, err)
	state := u.Query().Get("state")
	require.Len(t, state, 43)
	require.True(t, state[:8] == "pl_link_")
	raw, err = cache.Get(context.Background(), "uc:flow:"+platformDigest(linked.Result().Cookies()[0].Value+":"+state)).Bytes()
	require.NoError(t, err)
	var pending ucFlow
	require.NoError(t, json.Unmarshal(raw, &pending))
	require.True(t, pending.OPC && pending.Direct)
	require.Empty(t, flow.Identity.UID)
	require.True(t, matchesUCenterFlow(flow, "1000000000002"))
	require.False(t, matchesUCenterFlow(flow, "01"))
	require.False(t, matchesUCenterFlow(ucFlow{Identity: service.UCenterIdentity{UID: "1000000000002"}}, "1000000000003"))
}

func TestGenericOIDCUsesUCenterAccountFlow(t *testing.T) {
	h := newOIDCOAuthTestHandler(t, false, config.OIDCConnectConfig{Enabled: true, IssuerURL: ucIssuer + "/"})
	router := gin.New()
	router.GET("/start", h.OIDCOAuthStart)
	router.POST("/start", h.OIDCOAuthStart)
	router.GET("/bind/start", h.OIDCOAuthStart)
	router.GET("/callback", h.OIDCOAuthCallback)
	start := httptest.NewRecorder()
	router.ServeHTTP(start, httptest.NewRequest("GET", "/start", nil))
	require.Equal(t, 302, start.Code)
	require.Equal(t, "/api/v1/auth/ucenter/start", start.Header().Get("Location"))
	post := httptest.NewRecorder()
	router.ServeHTTP(post, httptest.NewRequest("POST", "/start", nil))
	require.Equal(t, 200, post.Code)
	require.Contains(t, post.Body.String(), "/api/v1/auth/ucenter/start")
	bind := httptest.NewRecorder()
	router.ServeHTTP(bind, httptest.NewRequest("GET", "/bind/start", nil))
	require.Equal(t, 400, bind.Code)
	callback := httptest.NewRecorder()
	router.ServeHTTP(callback, httptest.NewRequest("GET", "/callback", nil))
	require.Equal(t, 400, callback.Code)
}

func TestUCenterEncryptedCredential(t *testing.T) {
	dir := t.TempDir()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	path := filepath.Join(dir, "key.pem")
	require.NoError(t, os.WriteFile(path, pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)}), 0600))
	t.Setenv("SUB2API_UCENTER_KEY_FILE", path)
	path = filepath.Join(dir, "business.enc")
	t.Setenv("SUB2API_UCENTER_SECRET_FILE", path)
	t.Setenv("SUB2API_UCENTER_SECRET", "wrong")
	_, err = ucBusinessSecret()
	require.Error(t, err)
	secret := strings.Repeat("a", 43)
	data, err := rsa.EncryptOAEP(sha256.New(), rand.Reader, &key.PublicKey, []byte(secret), nil)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(path, data, 0600))
	got, err := ucBusinessSecret()
	require.NoError(t, err)
	require.Equal(t, secret, got)
	data[0] ^= 1
	require.NoError(t, os.WriteFile(path, data, 0600))
	_, err = ucBusinessSecret()
	require.Error(t, err)
}
