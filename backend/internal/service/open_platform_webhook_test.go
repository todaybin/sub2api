// Copyright (c) 2026 WorkMesh. 保留所有权利。
package service

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/payment"
	"github.com/stretchr/testify/require"
)

func TestOpenPlatformWebhookAcknowledgement(t *testing.T) {
	client := newPaymentConfigServiceTestClient(t)
	_, err := client.ExecContext(context.Background(), "CREATE TABLE open_platform_webhooks(app_id INTEGER PRIMARY KEY,version INTEGER,enabled BOOLEAN)")
	require.NoError(t, err)
	_, err = client.ExecContext(context.Background(), "INSERT INTO open_platform_webhooks VALUES(1,1,true)")
	require.NoError(t, err)
	encryption := []byte("0123456789abcdef0123456789abcdef")
	secret := "webhook-test-secret"
	encrypted, err := payment.Encrypt(secret, encryption) //nolint:staticcheck // 测试使用生产回调密钥的加密格式。
	require.NoError(t, err)
	svc := &PaymentService{entClient: client, configService: &PaymentConfigService{encryptionKey: encryption}}
	for _, test := range []struct {
		name       string
		status     int
		body, want string
	}{
		{"精确确认", 200, "success", "success"},
		{"额外换行", 200, "success\n", "invalid_acknowledgement"},
		{"JSON响应", 200, `{"success":true}`, "invalid_acknowledgement"},
		{"非200", 201, "success", "http_201"},
		{"重定向", 302, "success", "http_302"},
	} {
		t.Run(test.name, func(t *testing.T) {
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				body, readErr := io.ReadAll(r.Body)
				require.NoError(t, readErr)
				mac := hmac.New(sha256.New, []byte(secret))
				_, _ = mac.Write([]byte(r.Header.Get("X-Webhook-Timestamp") + "."))
				_, _ = mac.Write(body)
				require.Equal(t, hex.EncodeToString(mac.Sum(nil)), r.Header.Get("X-Webhook-Signature"))
				require.Equal(t, "application/json", r.Header.Get("Content-Type"))
				w.WriteHeader(test.status)
				_, _ = w.Write([]byte(test.body))
			}))
			defer server.Close()
			previous := openPlatformWebhookClient
			openPlatformWebhookClient = server.Client()
			openPlatformWebhookClient.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
			defer func() { openPlatformWebhookClient = previous }()
			got := svc.deliverOpenPlatformWebhook(context.Background(), openPlatformDeliveryJob{
				Event:   OpenPlatformEvent{ID: 5, AppID: 1, Type: "usage.settled", CreatedAt: time.Unix(1, 0), Data: []byte(`{"external_user_id":" 客户 "}`)},
				Version: 1, URL: server.URL, EncryptedSecret: encrypted,
			})
			require.Equal(t, test.want, got)
		})
	}
}
