// Copyright (c) 2026 WorkMesh. 保留所有权利。
package service

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"time"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/payment"
	"github.com/Wei-Shaw/sub2api/internal/util/urlvalidator"
	"github.com/google/uuid"
)

type OpenPlatformWebhook struct {
	URL     string `json:"url"`
	Enabled bool   `json:"enabled"`
	Secret  string `json:"secret,omitempty"`
}

type OpenPlatformEvent struct {
	ID        int64           `json:"event_id"`
	Type      string          `json:"event_type"`
	AppID     int64           `json:"app_id"`
	CreatedAt time.Time       `json:"created_at"`
	Data      json.RawMessage `json:"data"`
}

type OpenPlatformDelivery struct {
	EventID     int64      `json:"event_id"`
	Status      string     `json:"status"`
	Attempts    int        `json:"attempts"`
	NextAttempt *time.Time `json:"next_attempt_at"`
	LastAttempt *time.Time `json:"last_attempt_at"`
	Outcome     string     `json:"last_outcome"`
}

func (s *OpenPlatform) Webhook(ctx context.Context, appID int64) (OpenPlatformWebhook, error) {
	var hook OpenPlatformWebhook
	err := openPlatformOne(ctx, s.db, "SELECT url,enabled FROM open_platform_webhooks WHERE app_id=$1", []any{appID}, &hook.URL, &hook.Enabled)
	if err == errOpenPlatformNotFound {
		err = nil
	}
	return hook, err
}

func (s *PaymentService) SaveOpenPlatformWebhook(ctx context.Context, appID int64, target string, enabled bool) (OpenPlatformWebhook, error) {
	hook := OpenPlatformWebhook{URL: target, Enabled: enabled}
	if len(target) > 2048 || (enabled && target == "") {
		return hook, errOpenPlatformInvalid
	}
	if target != "" {
		u, err := url.Parse(target)
		if err != nil || u.User != nil || u.Fragment != "" {
			return hook, errOpenPlatformInvalid
		}
		if _, err := urlvalidator.ValidateHTTPSURL(target, urlvalidator.ValidationOptions{}); err != nil {
			return hook, errOpenPlatformInvalid
		}
	}
	platform := s.OpenPlatform()
	err := platform.transact(ctx, func(db *dbent.Client) error {
		var id int64
		if err := openPlatformOne(ctx, db, "SELECT id FROM open_platform_applications WHERE id=$1 FOR UPDATE", []any{appID}, &id); err != nil {
			return err
		}
		var current OpenPlatformWebhook
		err := openPlatformOne(ctx, db, "SELECT url,enabled FROM open_platform_webhooks WHERE app_id=$1", []any{appID}, &current.URL, &current.Enabled)
		if err != nil && err != errOpenPlatformNotFound {
			return err
		}
		if err == nil && current.URL == target && current.Enabled == enabled {
			return nil
		}
		encrypted := ""
		if enabled {
			var raw [32]byte
			if _, err := rand.Read(raw[:]); err != nil {
				return err
			}
			hook.Secret = hex.EncodeToString(raw[:])
			encrypted, err = payment.Encrypt(hook.Secret, s.configService.encryptionKey) //nolint:staticcheck // 回调签名密钥继续加密存储。
			if err != nil {
				return err
			}
		}
		_, err = db.ExecContext(ctx, `INSERT INTO open_platform_webhooks(app_id,url,enabled,secret)
			VALUES($1,$2,$3,$4)
			ON CONFLICT(app_id) DO UPDATE SET url=excluded.url,enabled=excluded.enabled,secret=excluded.secret,
			version=open_platform_webhooks.version+1`, appID, target, enabled, encrypted)
		if err != nil {
			return err
		}
		_, err = db.ExecContext(ctx, `UPDATE open_platform_deliveries SET status='cancelled',next_attempt_at=NULL
			WHERE app_id=$1 AND status='pending'`, appID)
		return err
	})
	return hook, err
}

func openPlatformAppendEvent(ctx context.Context, db openPlatformSQL, appID int64, typ string, data any) error {
	encoded, err := json.Marshal(data)
	if err != nil {
		return err
	}
	// 在同一应用内按提交顺序分配事件编号，避免轮询游标跳过迟到提交。
	if _, err = db.ExecContext(ctx, "SELECT pg_advisory_xact_lock(hashtextextended('open-platform-events:' || $1::text,0))", appID); err != nil {
		return err
	}
	_, err = db.ExecContext(ctx, `WITH event AS (
		INSERT INTO open_platform_events(app_id,event_type,data) VALUES($1,$2,$3::jsonb) RETURNING id,app_id
	)
	INSERT INTO open_platform_deliveries(event_id,app_id,version)
	SELECT e.id,e.app_id,w.version FROM event e JOIN open_platform_webhooks w ON w.app_id=e.app_id AND w.enabled`,
		appID, typ, string(encoded))
	return err
}

func (s *OpenPlatform) Events(ctx context.Context, appID, after int64) ([]OpenPlatformEvent, error) {
	return openPlatformList(ctx, s.db, `SELECT id,event_type,app_id,created_at,data FROM open_platform_events
		WHERE app_id=$1 AND id>$2 ORDER BY id LIMIT 101`, []any{appID, after}, func(rows *sql.Rows, e *OpenPlatformEvent) error {
		return rows.Scan(&e.ID, &e.Type, &e.AppID, &e.CreatedAt, &e.Data)
	})
}

func (s *OpenPlatform) Deliveries(ctx context.Context, appID, before int64) ([]OpenPlatformDelivery, error) {
	return openPlatformList(ctx, s.db, `SELECT event_id,status,attempts,next_attempt_at,last_attempt_at,last_outcome
		FROM open_platform_deliveries WHERE app_id=$1 AND ($2=0 OR event_id<$2) ORDER BY event_id DESC LIMIT 100`,
		[]any{appID, before}, func(rows *sql.Rows, d *OpenPlatformDelivery) error {
			return rows.Scan(&d.EventID, &d.Status, &d.Attempts, &d.NextAttempt, &d.LastAttempt, &d.Outcome)
		})
}

const openPlatformMaxAttempts = 20

func openPlatformRetryDelay(attempt int) time.Duration {
	switch attempt {
	case 1:
		return time.Minute
	case 2:
		return 5 * time.Minute
	case 3:
		return 10 * time.Minute
	case 4:
		return 20 * time.Minute
	}
	return (30 * time.Minute) << (attempt - 5)
}

type openPlatformDeliveryJob struct {
	Event           OpenPlatformEvent
	Attempt         int
	Version         int64
	URL             string
	EncryptedSecret string
}

func (s *PaymentService) DispatchOpenPlatformWebhooks(ctx context.Context) error {
	worker := uuid.NewString()
	_, err := s.entClient.ExecContext(ctx, `UPDATE open_platform_deliveries SET status='exhausted',next_attempt_at=NULL,
		last_outcome='confirmation_unknown' WHERE status='pending' AND attempts>=20 AND lease_expires_at<=now()`)
	if err != nil {
		return err
	}
	for i := 0; i < 20; i++ {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		job, err := s.claimOpenPlatformWebhook(ctx, worker)
		if err == errOpenPlatformNotFound {
			return nil
		}
		if err != nil {
			return err
		}
		outcome := s.deliverOpenPlatformWebhook(ctx, job)
		status := "pending"
		var due *time.Time
		switch {
		case outcome == "success":
			status = "delivered"
		case job.Attempt >= openPlatformMaxAttempts:
			status = "exhausted"
		default:
			next := time.Now().Add(openPlatformRetryDelay(job.Attempt))
			due = &next
		}
		if _, err = s.entClient.ExecContext(ctx, `UPDATE open_platform_deliveries
			SET status=$2,last_outcome=$3,next_attempt_at=$4,lease_owner=NULL,lease_expires_at=NULL
			WHERE event_id=$1 AND lease_owner=$5 AND status='pending'`, job.Event.ID, status, outcome, due, worker); err != nil {
			return err
		}
	}
	return nil
}

func (s *PaymentService) claimOpenPlatformWebhook(ctx context.Context, worker string) (openPlatformDeliveryJob, error) {
	var job openPlatformDeliveryJob
	err := openPlatformOne(ctx, s.entClient, `WITH due AS (
		SELECT d.event_id FROM open_platform_deliveries d WHERE d.status='pending' AND d.attempts<20
		  AND d.next_attempt_at<=now() AND (d.lease_expires_at IS NULL OR d.lease_expires_at<=now())
		ORDER BY d.next_attempt_at,d.event_id LIMIT 1 FOR UPDATE SKIP LOCKED
	), claimed AS (
		UPDATE open_platform_deliveries d SET lease_owner=$1,lease_expires_at=now()+interval '90 seconds',
		attempts=d.attempts+1,last_attempt_at=now()
		FROM due WHERE d.event_id=due.event_id RETURNING d.event_id,d.app_id,d.attempts,d.version
	)
	SELECT e.id,e.event_type,e.app_id,e.created_at,e.data,c.attempts,c.version,w.url,w.secret
	FROM claimed c JOIN open_platform_events e ON e.id=c.event_id
	JOIN open_platform_webhooks w ON w.app_id=c.app_id AND w.version=c.version AND w.enabled`,
		[]any{worker}, &job.Event.ID, &job.Event.Type, &job.Event.AppID, &job.Event.CreatedAt, &job.Event.Data, &job.Attempt, &job.Version, &job.URL, &job.EncryptedSecret)
	return job, err
}

var openPlatformWebhookClient = &http.Client{
	Timeout:       10 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	Transport: &http.Transport{
		DialContext:     openPlatformPublicDial,
		IdleConnTimeout: 30 * time.Second,
		MaxIdleConns:    16,
	},
}

var openPlatformBlockedNetworks = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"), netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("192.0.0.0/24"), netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("240.0.0.0/4"), netip.MustParsePrefix("64:ff9b::/96"),
	netip.MustParsePrefix("64:ff9b:1::/48"), netip.MustParsePrefix("2002::/16"),
}

func openPlatformPublicDial(ctx context.Context, network, address string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, err
	}
	ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	if err != nil {
		return nil, err
	}
	for _, ip := range ips {
		ip = ip.Unmap()
		if !ip.IsGlobalUnicast() || ip.IsPrivate() {
			return nil, errors.New("回调目标必须为公网地址")
		}
		for _, prefix := range openPlatformBlockedNetworks {
			if prefix.Contains(ip) {
				return nil, errors.New("回调目标必须为公网地址")
			}
		}
	}
	dialer := net.Dialer{Timeout: 5 * time.Second}
	for _, ip := range ips {
		conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
		if err == nil {
			return conn, nil
		}
	}
	return nil, errors.New("无法连接回调目标")
}

func (s *PaymentService) deliverOpenPlatformWebhook(ctx context.Context, job openPlatformDeliveryJob) string {
	var active int64
	if err := openPlatformOne(ctx, s.entClient, `SELECT app_id FROM open_platform_webhooks WHERE app_id=$1 AND version=$2 AND enabled`,
		[]any{job.Event.AppID, job.Version}, &active); err != nil {
		return "configuration_unavailable"
	}
	secret, err := payment.Decrypt(job.EncryptedSecret, s.configService.encryptionKey) //nolint:staticcheck // 读取已存储的回调签名密钥。
	if err != nil {
		return "secret_unavailable"
	}
	body, err := json.Marshal(job.Event)
	if err != nil {
		return "invalid_event"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, job.URL, bytes.NewReader(body))
	if err != nil || req.URL.Scheme != "https" {
		return "invalid_url"
	}
	timestamp := strconv.FormatInt(time.Now().Unix(), 10)
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(timestamp + "."))
	_, _ = mac.Write(body)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Webhook-Timestamp", timestamp)
	req.Header.Set("X-Webhook-Signature", hex.EncodeToString(mac.Sum(nil)))
	resp, err := openPlatformWebhookClient.Do(req)
	if err != nil {
		return "connection_failed"
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return fmt.Sprintf("http_%d", resp.StatusCode)
	}
	ack, err := io.ReadAll(io.LimitReader(resp.Body, 8))
	if err != nil || string(ack) != "success" {
		return "invalid_acknowledgement"
	}
	return "success"
}

func (s *PaymentOrderExpiryService) runOpenPlatformWebhooks() {
	defer s.wg.Done()
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	for {
		select {
		case <-ticker.C:
			run, stop := context.WithTimeout(ctx, 30*time.Second)
			err := s.paymentSvc.DispatchOpenPlatformWebhooks(run)
			stop()
			if err != nil && !errors.Is(err, context.DeadlineExceeded) {
				slog.Warn("投递开放平台账单失败", "error", err)
			}
		case <-s.stopCh:
			return
		}
	}
}
