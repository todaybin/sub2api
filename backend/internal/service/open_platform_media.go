// Copyright (c) 2026 WorkMesh. 保留所有权利。
package service

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/tidwall/gjson"
)

// 只持久化计费和归属快照，任务输入及供应商凭据保留在原业务存储。
type OpenPlatformVideoTask struct {
	ReservationID string                   `json:"reservation_id"`
	TaskID        string                   `json:"task_id"`
	AccountID     int64                    `json:"account_id"`
	APIKeyID      int64                    `json:"api_key_id"`
	GroupID       int64                    `json:"group_id"`
	Rate          float64                  `json:"rate"`
	Scope         OpenPlatformBillingScope `json:"scope"`
	Endpoint      GrokMediaEndpoint        `json:"endpoint"`
	Pending       GrokVideoPendingBilling  `json:"pending"`
	Group         *Group                   `json:"group"`
	State         string                   `json:"state"`
	Command       *UsageBillingCommand     `json:"-"`
}

type OpenPlatformVideoRepository interface {
	BeginOpenPlatformVideo(context.Context, *OpenPlatformVideoTask) error
	AcceptOpenPlatformVideo(context.Context, string, string, GrokVideoPendingBilling) error
	FindOpenPlatformVideo(context.Context, OpenPlatformBillingScope, string) (*OpenPlatformVideoTask, error)
	ClaimOpenPlatformVideo(context.Context) (*OpenPlatformVideoTask, error)
	FinishOpenPlatformVideo(context.Context, string, string) error
}

func (s *OpenAIGatewayService) openPlatformVideoRepository() OpenPlatformVideoRepository {
	if wrapper, ok := s.usageBillingRepo.(interface {
		OpenPlatformVideoRepository() OpenPlatformVideoRepository
	}); ok {
		return wrapper.OpenPlatformVideoRepository()
	}
	repo, _ := s.usageBillingRepo.(OpenPlatformVideoRepository)
	return repo
}

func (s *OpenAIGatewayService) BeginOpenPlatformVideo(ctx context.Context, key *APIKey, accountID int64, endpoint GrokMediaEndpoint, pending GrokVideoPendingBilling) error {
	scope, ok := OpenPlatformBillingFromContext(ctx)
	if !ok {
		return nil
	}
	repo := s.openPlatformVideoRepository()
	payment := PointsPaymentFromContext(ctx)
	if repo == nil || payment == nil || key == nil || key.Group == nil {
		return ErrBillingServiceUnavailable
	}
	return repo.BeginOpenPlatformVideo(ctx, &OpenPlatformVideoTask{
		ReservationID: payment.ID, AccountID: accountID, APIKeyID: key.ID, GroupID: payment.GroupID, Rate: payment.Rate,
		Scope: scope, Endpoint: endpoint, Pending: pending, Group: key.Group,
	})
}

func (s *OpenAIGatewayService) acceptOpenPlatformVideo(ctx context.Context, taskID string, pending GrokVideoPendingBilling) error {
	if _, ok := OpenPlatformBillingFromContext(ctx); !ok {
		return nil
	}
	repo := s.openPlatformVideoRepository()
	payment := PointsPaymentFromContext(ctx)
	if repo == nil || payment == nil || taskID == "" {
		return ErrBillingServiceUnavailable
	}
	// 请求取消后仍保存上游已接受的任务，供后台恢复结算。
	save, stop := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer stop()
	return repo.AcceptOpenPlatformVideo(save, payment.ID, taskID, pending)
}

// 仅在确认未提交或供应商明确拒绝时释放预扣，网络结果未知由管理员核对。
func openPlatformVideoRequestRejected(status int) bool {
	switch status {
	case http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound,
		http.StatusMethodNotAllowed, http.StatusRequestEntityTooLarge, http.StatusUnsupportedMediaType,
		http.StatusUnprocessableEntity, http.StatusTooManyRequests:
		return true
	default:
		return false
	}
}

func (s *OpenAIGatewayService) releaseRejectedOpenPlatformVideo(ctx context.Context, endpoint GrokMediaEndpoint) {
	if _, ok := OpenPlatformBillingFromContext(ctx); !ok {
		return
	}
	switch endpoint {
	case SeedanceEndpointCreate, GrokMediaEndpointVideosGenerations, GrokMediaEndpointVideosEdits, GrokMediaEndpointVideosExtensions:
	default:
		return
	}
	payment := PointsPaymentFromContext(ctx)
	repo := s.openPlatformVideoRepository()
	if payment == nil || repo == nil {
		return
	}
	release, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err := repo.FinishOpenPlatformVideo(release, payment.ID, "failed"); err != nil {
		slog.Error("释放未创建的视频预扣失败", "reservation_id", payment.ID, "error", err)
	}
}

func (s *OpenAIGatewayService) OpenPlatformVideoAccount(ctx context.Context, taskID string) (int64, error) {
	scope, ok := OpenPlatformBillingFromContext(ctx)
	if !ok {
		return 0, ErrBillingServiceUnavailable
	}
	repo := s.openPlatformVideoRepository()
	if repo == nil {
		return 0, ErrBillingServiceUnavailable
	}
	task, err := repo.FindOpenPlatformVideo(ctx, scope, taskID)
	if err != nil {
		return 0, err
	}
	return task.AccountID, nil
}

func (s *OpenAIGatewayService) startOpenPlatformMediaWorker() {
	if s.openPlatformVideoRepository() == nil || s.billingCacheService == nil || s.accountRepo == nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.openPlatformMediaCancel = cancel
	s.openPlatformMediaDone = make(chan struct{})
	go func() {
		defer close(s.openPlatformMediaDone)
		ticker := time.NewTicker(5 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				run, stop := context.WithTimeout(ctx, 45*time.Second)
				if err := s.reconcileOpenPlatformVideos(run); err != nil && !errors.Is(err, context.Canceled) {
					slog.Warn("恢复开放平台视频结算失败", "error", err)
				}
				if err := s.reconcileOpenPlatformLive(run); err != nil && !errors.Is(err, context.Canceled) {
					slog.Warn("恢复开放平台通话计费失败", "error", err)
				}
				stop()
			}
		}
	}()
}

func (s *OpenAIGatewayService) stopOpenPlatformMediaWorker() {
	if s.openPlatformMediaCancel != nil {
		s.openPlatformMediaCancel()
		<-s.openPlatformMediaDone
	}
}

func (s *OpenAIGatewayService) reconcileOpenPlatformVideos(ctx context.Context) error {
	repo := s.openPlatformVideoRepository()
	for i := 0; i < 10; i++ {
		task, err := repo.ClaimOpenPlatformVideo(ctx)
		if err != nil {
			return err
		}
		if task == nil {
			return nil
		}
		if err = s.settleOpenPlatformVideo(ctx, repo, task); err != nil {
			slog.Warn("结算开放平台视频失败", "task_id", task.TaskID, "reservation_id", task.ReservationID, "error", err)
		}
	}
	return nil
}

func (s *OpenAIGatewayService) settleOpenPlatformVideo(ctx context.Context, repo OpenPlatformVideoRepository, task *OpenPlatformVideoTask) error {
	// 首次结算命令已固定价格，重试直接重放持久化命令。
	if task.Command != nil {
		if _, err := s.usageBillingRepo.Apply(ctx, task.Command); err != nil {
			return err
		}
		return repo.FinishOpenPlatformVideo(ctx, task.ReservationID, "settled")
	}
	account, err := s.accountRepo.GetByID(ctx, task.AccountID)
	if err != nil {
		return err
	}
	ctx = WithOpenPlatformBilling(ctx, task.Scope)
	result, terminal, err := s.pollOpenPlatformVideo(ctx, account, task)
	if err != nil {
		return err
	}
	if terminal == "failed" {
		return repo.FinishOpenPlatformVideo(ctx, task.ReservationID, "failed")
	}
	if result == nil {
		return nil
	}
	user, err := s.userRepo.GetByID(ctx, task.Scope.OwnerID)
	if err != nil {
		return err
	}
	key := &APIKey{ID: task.APIKeyID, UserID: user.ID, User: user, GroupID: &task.GroupID, Group: task.Group, RoutingMode: "single", Status: StatusActive}
	payment := &PointsPayment{ID: task.ReservationID, UserID: user.ID, APIKeyID: key.ID, GroupID: task.GroupID, Rate: task.Rate}
	ctx = context.WithValue(ctx, pointsPaymentContextKey{}, payment)
	err = s.RecordUsage(ctx, &OpenAIRecordUsageInput{
		Result: result, APIKey: key, User: user, Account: account, QuotaPlatform: account.Platform,
		RequestPayloadHash: HashUsageRequestPayload([]byte(task.TaskID)),
		InboundEndpoint:    "/v1/videos", UpstreamEndpoint: string(task.Endpoint),
	})
	if err != nil {
		return err
	}
	return repo.FinishOpenPlatformVideo(ctx, task.ReservationID, "settled")
}

func (s *OpenAIGatewayService) pollOpenPlatformVideo(ctx context.Context, account *Account, task *OpenPlatformVideoTask) (*OpenAIForwardResult, string, error) {
	var target, token string
	var err error
	if task.Endpoint.IsSeedance() {
		base, baseErr := s.validateUpstreamBaseURL(account.GetCredential("base_url"))
		if baseErr != nil {
			return nil, "", baseErr
		}
		target, err = buildSeedanceURL(base, SeedanceEndpointStatus, strings.TrimPrefix(task.TaskID, "seedance:"))
		token = account.GetCredential("api_key")
	} else {
		target, err = buildGrokMediaURL(account, s.cfg, GrokMediaEndpointVideoStatus, task.TaskID)
		if err == nil {
			token, _, err = s.getRequestCredential(ctx, nil, account)
		}
	}
	if err != nil {
		return nil, "", err
	}
	req, err := http.NewRequestWithContext(WithHTTPUpstreamRedirectsDisabled(ctx), http.MethodGet, target, nil)
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")
	if account.IsGrokOAuth() && isGrokCLIProxyTarget(target) {
		applyGrokCLIHeaders(req.Header)
	}
	account.ApplyHeaderOverrides(req.Context(), req.Header)
	proxy := ""
	if account.Proxy != nil {
		proxy = account.Proxy.URL()
	}
	resp, err := s.httpUpstream.Do(req, proxy, account.ID, account.Concurrency)
	if err != nil {
		return nil, "", err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, "", fmt.Errorf("查询视频 %s 返回 HTTP %d", task.TaskID, resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20+1))
	if err != nil {
		return nil, "", err
	}
	if len(raw) > 2<<20 || !gjson.ValidBytes(raw) {
		return nil, "", fmt.Errorf("视频状态响应无效")
	}
	return openPlatformVideoResult(task, raw)
}

func openPlatformForwardMetadata(ctx context.Context, result *OpenAIForwardResult) (string, map[string]any) {
	if _, ok := OpenPlatformBillingFromContext(ctx); !ok || result == nil {
		return "", nil
	}
	metadata := map[string]any{}
	media := "text"
	if result.ImageCount > 0 {
		media = "image"
	}
	if result.AudioUsage != nil {
		media = "audio"
		metadata["audio_mode"] = result.AudioUsage.Mode
		metadata["audio_units"] = result.AudioUsage.DurationOrUnits
	}
	if result.VideoCount > 0 || strings.HasPrefix(result.ResponseID, "seedance:") {
		media = "video"
		metadata["task_id"] = result.ResponseID
		metadata["video_count"] = result.VideoCount
		metadata["duration_seconds"] = result.VideoDurationSeconds
		metadata["resolution"] = result.VideoResolution
	}
	return media, metadata
}

func openPlatformVideoResult(task *OpenPlatformVideoTask, raw []byte) (*OpenAIForwardResult, string, error) {
	status := gjson.GetBytes(raw, "status").String()
	switch status {
	case "failed", "cancelled", "canceled", "expired":
		return nil, "failed", nil
	}
	result := &OpenAIForwardResult{
		RequestID: StableGrokVideoBillingRequestID(task.TaskID), ResponseID: task.TaskID, Model: task.Pending.Model,
		BillingModel: firstNonEmpty(task.Pending.BillingModel, task.Pending.Model), UpstreamModel: task.Pending.UpstreamModel,
		Duration: GrokVideoE2EDuration(task.Pending.CreatedAt, time.Now()),
	}
	if task.Endpoint.IsSeedance() {
		if status != "succeeded" {
			return nil, "", nil
		}
		usage := gjson.GetBytes(raw, "usage.completion_tokens")
		if !usage.Exists() || usage.Type != gjson.Number || usage.Int() < 0 {
			return nil, "", fmt.Errorf("视频任务缺少供应商计量")
		}
		result.Usage.OutputTokens = int(usage.Int())
	} else {
		usage := grokMediaUsageFromResponse(GrokMediaEndpointVideoStatus, GrokMediaRequestInfo{}, raw)
		if usage.VideoCount <= 0 {
			return nil, "", nil
		}
		result.VideoCount = usage.VideoCount
		result.VideoDurationSeconds = usage.VideoDurationSeconds
		if result.VideoDurationSeconds <= 0 {
			result.VideoDurationSeconds = task.Pending.VideoDurationSeconds
		}
		result.VideoResolution = NormalizeVideoBillingResolutionOrDefault(task.Pending.VideoResolution)
	}
	return result, "settled", nil
}
