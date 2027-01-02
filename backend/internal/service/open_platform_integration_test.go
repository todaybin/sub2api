//go:build integration

// Copyright (c) 2026 WorkMesh. 保留所有权利。
package service_test

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"github.com/shopspring/decimal"
	"github.com/stripe/stripe-go/v85"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	dbent "github.com/Wei-Shaw/sub2api/ent"
	_ "github.com/Wei-Shaw/sub2api/ent/runtime"
	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/handler"
	"github.com/Wei-Shaw/sub2api/internal/payment"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
	"github.com/Wei-Shaw/sub2api/internal/repository"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/Wei-Shaw/sub2api/internal/service/speech"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/lib/pq"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type openPlatformTestLoadBalancer struct{}

func (openPlatformTestLoadBalancer) GetInstanceConfig(context.Context, int64) (map[string]string, error) {
	return map[string]string{"secretKey": "sk_test_open_platform", "currency": "CNY"}, nil
}
func (openPlatformTestLoadBalancer) SelectInstance(context.Context, string, payment.PaymentType, payment.Strategy, float64) (*payment.InstanceSelection, error) {
	return nil, fmt.Errorf("测试退款不需要重新选择渠道")
}

func TestOpenPlatformPostgresTransactions(t *testing.T) {
	t.Setenv("SUB2API_APPLICATION_KEY_ENCRYPTION_KEY", strings.Repeat("af", 32))
	dsn := os.Getenv("SUB2API_OPEN_PLATFORM_TEST_DSN")
	if dsn == "" {
		t.Skip("需要独立的开放平台测试数据库")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	adminDB, err := sql.Open("postgres", dsn)
	require.NoError(t, err)
	defer adminDB.Close()
	for attempt := 0; attempt < 100; attempt++ {
		err = adminDB.PingContext(ctx)
		if err == nil {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	require.NoError(t, err)
	database := "sub2api_open_platform_test_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	_, err = adminDB.ExecContext(ctx, "CREATE DATABASE "+pq.QuoteIdentifier(database))
	require.NoError(t, err)
	defer func() {
		_, err := adminDB.ExecContext(context.Background(), "DROP DATABASE "+pq.QuoteIdentifier(database)+" WITH (FORCE)")
		require.NoError(t, err)
	}()
	parsed, err := url.Parse(dsn)
	require.NoError(t, err)
	parsed.Path = "/" + database
	db, err := sql.Open("postgres", parsed.String())
	require.NoError(t, err)
	defer db.Close()
	require.NoError(t, repository.ApplyMigrations(ctx, db))
	client := dbent.NewClient(dbent.Driver(entsql.OpenDB(dialect.Postgres, db)))
	hub := service.NewOpenPlatform(client)
	owner, err := client.User.Create().SetExternalID("workmesh:test:personal:workmesh:user:42").SetEmail(uuid.NewString() + "@example.com").SetPasswordHash("test").Save(ctx)
	require.NoError(t, err)
	require.NoError(t, hub.CheckPortalOwner(ctx, owner.ID, "workmesh:test:personal:workmesh:user:42"))
	require.Error(t, hub.CheckPortalOwner(ctx, owner.ID, "workmesh:test:personal:workmesh:user:43"))
	require.Error(t, hub.CheckPortalOwner(ctx, owner.ID, "workmesh:test:team:workmesh:user:42"))
	t.Run("智能应用普通结算和店铺会员隔离", func(t *testing.T) {
		a, e := hub.CreateApplication(ctx, service.OpenPlatformApplicationInput{OwnerID: owner.ID, Name: "店铺助手"}, false)
		require.NoError(t, e)
		require.True(t, a.Smart)
		require.Nil(t, a.InferenceGroupID)
		require.NotNil(t, a.InferenceKeyID)
		keys, e := hub.ListKeys(ctx, a.ID, 0)
		require.NoError(t, e)
		require.Len(t, keys, 1)
		require.Len(t, keys[0].Scopes, 7)
		require.Empty(t, keys[0].Secret)
		_, e = hub.StoreRuntimeKey(ctx, owner.ID+1, a.ID, a.Version, "client:1")
		require.Error(t, e)
		_, e = hub.StoreRuntimeKey(ctx, owner.ID, a.ID, a.Version+1, "client:1")
		require.Error(t, e)
		k, e := hub.StoreRuntimeKey(ctx, owner.ID, a.ID, a.Version, "client:1")
		require.NoError(t, e)
		repeat, e := hub.StoreRuntimeKey(ctx, owner.ID, a.ID, a.Version, "client:1")
		require.NoError(t, e)
		require.True(t, k == repeat)
		id, regular, e := hub.InferenceIdentity(ctx, k, "")
		require.NoError(t, e)
		require.True(t, regular.OwnerBilling && regular.Smart)
		require.Equal(t, *a.InferenceKeyID, id)
		_, _, e = hub.AccountInferenceIdentity(ctx, k, "unknown", false)
		require.Error(t, e)
		_, e = hub.CreateAccount(ctx, a.ID, service.OpenPlatformAccountInput{ExternalUserID: "member-1"})
		require.NoError(t, e)
		id, member, e := hub.AccountInferenceIdentity(ctx, k, "member-1", false)
		require.NoError(t, e)
		require.False(t, member.OwnerBilling)
		require.True(t, member.Smart)
		require.Positive(t, member.WalletID)
		require.Equal(t, *a.InferenceKeyID, id)

		_, e = hub.Wallet(ctx, a.ID, 0)
		require.Error(t, e)
		_, e = hub.Authenticate(ctx, k, "owner:allocate")
		require.Error(t, e)
		fund, e := hub.OwnerAllocationKey(ctx, owner.ID, a.ID, a.Version, "client:1")
		require.NoError(t, e)
		_, e = hub.Authenticate(ctx, fund, "owner:allocate")
		require.NoError(t, e)
		_, _, e = hub.InferenceIdentity(ctx, fund, "")
		require.Error(t, e)
		var merchant int64
		require.NoError(t, db.QueryRowContext(ctx, "SELECT merchant_id FROM open_platform_wallets WHERE id=$1", member.WalletID).Scan(&merchant))
		_, e = db.ExecContext(ctx, "UPDATE users SET points_balance=120,points_reserved=20 WHERE id=$1", owner.ID)
		require.NoError(t, e)
		_, e = hub.OwnerAllocate(ctx, a.ID, "large", "allocate", "101", merchant)
		require.Error(t, e)
		_, e = hub.OwnerAllocate(ctx, a.ID, "wrong", "allocate", "1", merchant+123)
		require.Error(t, e)
		errors := make(chan error, 8)
		for range 8 {
			go func() { _, err := hub.OwnerAllocate(ctx, a.ID, "single", "allocate", "100", merchant); errors <- err }()
		}
		for range 8 {
			require.NoError(t, <-errors)
		}
		_, e = hub.OwnerAllocate(ctx, a.ID, "single", "allocate", "99", merchant)
		require.Error(t, e)
		w, e := hub.Wallet(ctx, a.ID, merchant)
		require.NoError(t, e)
		require.Equal(t, "100.00000000", w.Available)
		r, e := hub.OwnerAllocate(ctx, a.ID, "refund", "cancel", "1", merchant)
		require.NoError(t, e)
		require.Equal(t, "cancelled", r.Status)
		r, e = hub.OwnerAllocate(ctx, a.ID, "refund", "allocate", "1", merchant)
		require.NoError(t, e)
		require.Equal(t, "cancelled", r.Status)
		report, e := hub.AccountPoints(ctx, owner.ID, a.ID, 0, 0)
		require.NoError(t, e)
		require.Equal(t, "0.00000000", report.Available)
		require.Len(t, report.Transfers, 1)
		regular.ExternalRequestID = "external-test"
		regular.ExternalUserID = "shop-test"
		require.NoError(t, service.RecordOwnerUsage(ctx, client, &service.UsageBillingCommand{OwnerRoute: &regular, UserID: owner.ID, APIKeyID: id, RequestID: "request-one", Model: "test", InputTokens: 100}, nil))
		entries, e := hub.Usage(ctx, a.ID, 0, 0, "shop-test", "", nil, nil, -1)
		require.NoError(t, e)
		require.Len(t, entries, 1)
		require.Equal(t, "owner", entries[0].WalletType)
		_, e = db.ExecContext(ctx, "UPDATE users SET points_balance=0,points_reserved=0 WHERE id=$1", owner.ID)
		require.NoError(t, e)
		require.NoError(t, hub.RevokeKey(ctx, a.ID, regular.AppKeyID))
		_, _, e = hub.InferenceIdentity(ctx, k, "")
		require.Error(t, e)
		_, _, e = hub.AccountInferenceIdentity(ctx, k, "member-1", false)
		require.Error(t, e)
	})
	t.Run("统一身份开启时不能用未关联的旧映射", func(t *testing.T) {
		t.Setenv("SUB2API_UCENTER_ENABLED", "1")
		_, e := hub.PlatformOwner(ctx, "workmesh:test:personal:workmesh:user:42")
		require.Error(t, e)
		require.Error(t, hub.CheckPortalOwner(ctx, owner.ID, "workmesh:test:personal:workmesh:user:42"))
	})
	t.Run("ucenter", func(t *testing.T) { testUCenterGrant(t, ctx, client, hub, owner.ID) })
	t.Run("直接开户与平台复用", func(t *testing.T) {
		i := service.UCenterIdentity{UID: "1000000000051", Account: uuid.NewString(), Number: "0123456851", External: "ucenter:1000000000051"}
		create := func(ctx context.Context, external string) (*service.User, error) {
			row, e := dbent.TxFromContext(ctx).Client().User.Create().SetExternalID(external).SetEmail(uuid.NewString() + "@example.com").SetPasswordHash("test").SetBalance(51).Save(ctx)
			if e != nil {
				return nil, e
			}
			return &service.User{ID: row.ID}, nil
		}
		link, e := hub.ReserveAuthorizedIdentity(ctx, i, "", create)
		require.NoError(t, e)
		receipt := uuid.NewString()
		require.NoError(t, hub.ActivateIdentity(ctx, i, link, receipt))
		a, e := hub.CreateApplication(ctx, service.OpenPlatformApplicationInput{OwnerID: link.User, Name: "统一账号应用"}, false)
		require.NoError(t, e)
		i.External = "workmesh:test:personal:workmesh:user:51"
		_, e = hub.ReserveAuthorizedIdentity(ctx, i, fmt.Sprint(owner.ID), create)
		require.ErrorIs(t, e, service.ErrIdentityConflict)
		i.Receipt = uuid.NewString()
		_, e = hub.ReserveAuthorizedIdentity(ctx, i, fmt.Sprint(link.User), create)
		require.ErrorIs(t, e, service.ErrIdentityConflict)
		i.Receipt = receipt
		migrated, e := hub.ReserveAuthorizedIdentity(ctx, i, fmt.Sprint(link.User), create)
		require.NoError(t, e)
		require.Equal(t, link.User, migrated.User)
		require.NoError(t, hub.ActivateIdentity(ctx, i, migrated, receipt))
		rows, e := hub.FilterApplications(ctx, link.User, 0, a.ID)
		require.NoError(t, e)
		require.Len(t, rows, 1)
		rows, e = hub.FilterApplications(ctx, owner.ID, 0, a.ID)
		require.NoError(t, e)
		require.Empty(t, rows)
		users := repository.NewUserRepository(client, db)
		for _, f := range []service.UserListFilters{{OwnerID: link.User}, {ApplicationID: a.ID}, {AccountNo: i.Number}} {
			f.IncludeOwnership = true
			matches, _, e := users.ListWithFilters(ctx, pagination.PaginationParams{Page: 1, PageSize: 10}, f)
			require.NoError(t, e)
			require.Len(t, matches, 1)
			require.Equal(t, link.User, matches[0].ID)
			require.Equal(t, i.Number, matches[0].UnifiedAccount)
			require.Equal(t, i.External, matches[0].ExternalID)
			require.EqualValues(t, 1, matches[0].ApplicationCount)
			require.EqualValues(t, 51, matches[0].Balance)
		}
	})
	t.Run("ucenter_preprovision", func(t *testing.T) { testUCenterPreprovision(t, ctx, client, hub) })
	child, err := client.User.Create().SetEmail(uuid.NewString() + "@example.com").SetPasswordHash("test").Save(ctx)
	require.NoError(t, err)
	outsider, err := client.User.Create().SetEmail(uuid.NewString() + "@example.com").SetPasswordHash("test").Save(ctx)
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, "INSERT INTO user_affiliates(user_id,inviter_id,aff_code) VALUES($1,$2,$3)", child.ID, owner.ID, strings.ReplaceAll(uuid.NewString(), "-", ""))
	require.NoError(t, err)
	app, err := hub.CreateApplication(ctx, service.OpenPlatformApplicationInput{OwnerID: owner.ID, Name: "应用A", Mode: "merchant"}, true)
	require.NoError(t, err)
	other, err := hub.CreateApplication(ctx, service.OpenPlatformApplicationInput{OwnerID: owner.ID, Name: "应用B", Mode: "merchant"}, true)
	require.NoError(t, err)
	_, err = hub.BindMerchant(ctx, app.ID, outsider.ID, "越权用户")
	require.Error(t, err)
	external := " 客户+%20中文 "
	merchant, err := hub.BindMerchant(ctx, app.ID, child.ID, external)
	require.NoError(t, err)
	require.Equal(t, external, merchant.ExternalUserID)
	_, err = hub.Transfer(ctx, other.ID, merchant.ID, "allocate", "cross", "1")
	require.Error(t, err)
	wallet, err := hub.Wallet(ctx, app.ID, 0)
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, "UPDATE open_platform_wallets SET balance=1000 WHERE id=$1", wallet.ID)
	require.NoError(t, err)
	const count = 8
	var wg sync.WaitGroup
	results := make([]service.OpenPlatformTransfer, count)
	errors := make([]error, count)
	for i := range results {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			results[i], errors[i] = hub.Transfer(ctx, app.ID, merchant.ID, "allocate", "transfer-001", "100")
		}(i)
	}
	wg.Wait()
	for i := range results {
		require.NoError(t, errors[i])
		require.Equal(t, results[0].ID, results[i].ID)
	}
	total, err := hub.Wallet(ctx, app.ID, 0)
	require.NoError(t, err)
	require.Equal(t, "900.00000000", total.Balance)
	sub, err := hub.Wallet(ctx, app.ID, merchant.ID)
	require.NoError(t, err)
	require.Equal(t, "100.00000000", sub.Balance)
	_, err = hub.Transfer(ctx, app.ID, merchant.ID, "reclaim", "transfer-001", "100")
	require.Error(t, err)
	_, err = db.ExecContext(ctx, "UPDATE open_platform_wallets SET reserved=90 WHERE id=$1", sub.ID)
	require.NoError(t, err)
	_, err = hub.Transfer(ctx, app.ID, merchant.ID, "reclaim", "reclaim-too-much", "11")
	require.Error(t, err)
	_, err = hub.Transfer(ctx, app.ID, merchant.ID, "reclaim", "reclaim-10", "10")
	require.NoError(t, err)
	tx, err := db.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer tx.Rollback()
	cmd := &service.UsageBillingCommand{RequestID: "text-request", Model: "model", InputTokens: 10, OutputTokens: 20, PointsReservationID: "fixture-reservation"}
	require.NoError(t, service.OpenPlatformSettleUsage(ctx, tx, cmd, app.ID, sub.ID, external, 90, 5))
	require.NoError(t, tx.Commit())
	sub, err = hub.Wallet(ctx, app.ID, merchant.ID)
	require.NoError(t, err)
	require.Equal(t, "85.00000000", sub.Balance)
	require.Equal(t, "0.00000000", sub.Reserved)
	usage, err := hub.Usage(ctx, app.ID, 0, 0, external, "", nil, nil)
	require.NoError(t, err)
	require.Len(t, usage, 1)
	merchantWallet, err := hub.Wallet(ctx, app.ID, merchant.ID)
	require.NoError(t, err)
	filtered, err := hub.Usage(ctx, app.ID, 0, 0, external, "", nil, nil, merchantWallet.ID)
	require.NoError(t, err)
	require.Equal(t, usage, filtered)
	totalUsage, err := hub.UsageSummary(ctx, app.ID, external, "", nil, nil, wallet.ID)
	require.NoError(t, err)
	require.Zero(t, totalUsage.Requests)
	subUsage, err := hub.UsageSummary(ctx, app.ID, external, "", nil, nil, merchantWallet.ID)
	require.NoError(t, err)
	require.EqualValues(t, 1, subUsage.Requests)
	require.Equal(t, external, *usage[0].ExternalUserID)
	require.Equal(t, "5.00000000", usage[0].Points)
	events, err := hub.Events(ctx, app.ID, 0)
	require.NoError(t, err)
	require.Len(t, events, 1)
	require.Equal(t, "usage.settled", events[0].Type)
	var personal string
	require.NoError(t, db.QueryRowContext(ctx, "SELECT points_balance::text FROM users WHERE id=$1", owner.ID).Scan(&personal))
	require.Equal(t, "0.00000000", personal)

	t.Run("批量图片冻结结算及隔离", func(t *testing.T) {
		group, err := client.Group.Create().SetName("开放平台测试积分组").SetIsExclusive(true).SetPlatform("openai").SetAllowPointsBilling(true).SetPointsPerUsd(100).Save(ctx)
		require.NoError(t, err)
		_, err = db.ExecContext(ctx, "INSERT INTO user_allowed_groups(user_id,group_id) VALUES($1,$2)", owner.ID, group.ID)
		require.NoError(t, err)
		groups, err := hub.InferenceGroups(ctx, app.ID)
		require.NoError(t, err)
		require.NotEmpty(t, groups)
		require.NoError(t, hub.SetInferenceGroup(ctx, app.ID, group.ID))
		configured, err := hub.Application(ctx, app.ID, owner.ID)
		require.NoError(t, err)
		require.NotNil(t, configured.InferenceKeyID)
		keyID := *configured.InferenceKeyID
		scope := &service.OpenPlatformBillingScope{AppID: app.ID, OwnerID: owner.ID, WalletID: sub.ID, ExternalUserID: external}
		billing := repository.NewUsageBillingRepository(client, db)
		createJob := func(batch string) {
			_, err = db.ExecContext(ctx, "INSERT INTO batch_image_jobs(batch_id,user_id,api_key_id,provider,model,item_count,open_platform_scope) VALUES($1,$2,$3,'gemini','image-model',1,jsonb_build_object('app_id',$4::bigint,'wallet_id',$5::bigint,'external_user_id',$6::text))", batch, owner.ID, keyID, app.ID, sub.ID, external)
			require.NoError(t, err)
		}
		command := func(batch, request string, hold, actual float64) *service.BatchImageBalanceHoldCommand {
			return &service.BatchImageBalanceHoldCommand{OpenPlatform: scope, UserID: owner.ID, APIKeyID: keyID, BatchID: batch, RequestID: request, HoldAmount: hold, ActualAmount: actual, Model: "image-model", ImageCount: 1}
		}
		createJob("batch-paid")
		_, err = billing.ReserveBatchImageBalance(ctx, command("batch-paid", "batch-reserve", 0.2, 0))
		require.NoError(t, err)
		held, err := hub.Wallet(ctx, app.ID, merchant.ID)
		require.NoError(t, err)
		require.Equal(t, "20.00000000", held.Reserved)
		_, err = billing.CaptureBatchImageBalance(ctx, command("batch-paid", "batch-capture", 0.2, 0.1))
		require.NoError(t, err)
		_, err = billing.CaptureBatchImageBalance(ctx, command("batch-paid", "batch-capture", 0.2, 0.1))
		require.NoError(t, err)
		paid, err := hub.Wallet(ctx, app.ID, merchant.ID)
		require.NoError(t, err)
		require.Equal(t, "75.00000000", paid.Balance)
		require.Equal(t, "0.00000000", paid.Reserved)
		createJob("batch-released")
		_, err = billing.ReserveBatchImageBalance(ctx, command("batch-released", "release-reserve", 0.1, 0))
		require.NoError(t, err)
		_, err = billing.ReleaseBatchImageBalance(ctx, command("batch-released", "release-final", 0.1, 0))
		require.NoError(t, err)
		_, err = billing.CaptureBatchImageBalance(ctx, command("batch-released", "release-capture", 0.1, 0.1))
		require.Error(t, err)
		createJob("batch-free")
		_, err = billing.ReserveBatchImageBalance(ctx, command("batch-free", "free-reserve", 0, 0))
		require.NoError(t, err)
		_, err = billing.CaptureBatchImageBalance(ctx, command("batch-free", "free-capture", 0, 0))
		require.NoError(t, err)
		batches := repository.NewBatchImageRepository(db)
		appCtx := service.WithOpenPlatformBilling(ctx, *scope)
		_, err = batches.GetBatchImageJobByBatchIDForOwner(appCtx, owner.ID, keyID, "batch-paid")
		require.NoError(t, err)
		_, err = batches.GetBatchImageJobByBatchIDForOwner(ctx, owner.ID, keyID, "batch-paid")
		require.Error(t, err)
		wrong := *scope
		wrong.ExternalUserID = external + " "
		_, err = batches.GetBatchImageJobByBatchIDForOwner(service.WithOpenPlatformBilling(ctx, wrong), owner.ID, keyID, "batch-paid")
		require.Error(t, err)
	})

	t.Run("Gemini 缓存按原始调用标识隔离", func(t *testing.T) {
		configured, err := hub.Application(ctx, app.ID, owner.ID)
		require.NoError(t, err)
		groupID, keyID := *configured.InferenceGroupID, *configured.InferenceKeyID
		account, err := client.Account.Create().SetName("缓存测试").SetPlatform("gemini").SetType("apikey").SetCredentials(map[string]any{}).Save(ctx)
		require.NoError(t, err)
		scope := service.OpenPlatformBillingScope{AppID: app.ID, WalletID: sub.ID, OwnerID: owner.ID, ExternalUserID: external}
		appCtx := service.WithOpenPlatformBilling(ctx, scope)
		cache := repository.NewGeminiCachedContentRepository(db)
		record := &service.GeminiCachedContent{PublicID: "openplatformcache", UserID: owner.ID, APIKeyID: keyID, GroupID: groupID, AccountID: account.ID, UpstreamName: "cachedContents/upstream", Model: "gemini", UpstreamModel: "gemini", ExpireTime: time.Now().Add(time.Hour)}
		require.NoError(t, cache.Create(appCtx, record))
		found, err := cache.GetForOwner(appCtx, keyID, record.PublicID)
		require.NoError(t, err)
		require.Equal(t, record.ID, found.ID)
		_, err = cache.GetForOwner(ctx, keyID, record.PublicID)
		require.ErrorIs(t, err, service.ErrGeminiCachedContentNotFound)
		scope.ExternalUserID = external + " "
		otherCtx := service.WithOpenPlatformBilling(ctx, scope)
		_, err = cache.GetForOwner(otherCtx, keyID, record.PublicID)
		require.ErrorIs(t, err, service.ErrGeminiCachedContentNotFound)
		rows, err := cache.ListForOwner(otherCtx, keyID, groupID, time.Now(), 0, 10)
		require.NoError(t, err)
		require.Empty(t, rows)
	})

	t.Run("异步视频冻结及重启恢复", func(t *testing.T) {
		configured, err := hub.Application(ctx, app.ID, owner.ID)
		require.NoError(t, err)
		keyID, groupID := *configured.InferenceKeyID, *configured.InferenceGroupID
		account, err := client.Account.Create().SetName("视频测试").SetPlatform("grok").SetType("apikey").SetCredentials(map[string]any{}).Save(ctx)
		require.NoError(t, err)
		scope := service.OpenPlatformBillingScope{AppID: app.ID, OwnerID: owner.ID, WalletID: sub.ID, ExternalUserID: external}
		appCtx := service.WithOpenPlatformBilling(ctx, scope)
		users := repository.NewUserRepository(client, db).(service.PointsRepository)
		billing := repository.NewUsageBillingRepository(client, db)
		wrapper := service.NewUsageBillingLaneCombiner(billing)
		defer wrapper.Stop()
		videos := wrapper.OpenPlatformVideoRepository()
		require.NotNil(t, videos)
		rate, err := users.ReservePoints(appCtx, "video-hold", owner.ID, keyID, groupID, 0.2)
		require.NoError(t, err)
		task := &service.OpenPlatformVideoTask{ReservationID: "video-hold", Scope: scope, APIKeyID: keyID, AccountID: account.ID, GroupID: groupID, Rate: rate, Endpoint: service.GrokMediaEndpointVideosGenerations, Pending: service.GrokVideoPendingBilling{Model: "video", CreatedAt: service.GrokVideoPendingCreatedAtNow()}}
		require.NoError(t, videos.BeginOpenPlatformVideo(appCtx, task))
		require.NoError(t, users.ReleasePoints(ctx, "video-hold"))
		held, err := hub.Wallet(ctx, app.ID, merchant.ID)
		require.NoError(t, err)
		require.Equal(t, "20.00000000", held.Reserved)
		require.NoError(t, videos.AcceptOpenPlatformVideo(ctx, "video-hold", "upstream-video", service.GrokVideoPendingBilling{Model: "video", VideoResolution: "720p"}))
		restored, err := videos.ClaimOpenPlatformVideo(ctx)
		require.NoError(t, err)
		require.NotNil(t, restored)
		require.Equal(t, "upstream-video", restored.TaskID)
		require.Equal(t, external, restored.Scope.ExternalUserID)
		require.Equal(t, task.Pending.CreatedAt, restored.Pending.CreatedAt)
		wrong := scope
		wrong.ExternalUserID = external + " "
		_, err = videos.FindOpenPlatformVideo(service.WithOpenPlatformBilling(ctx, wrong), wrong, "upstream-video")
		require.Error(t, err)
		_, err = billing.Apply(ctx, &service.UsageBillingCommand{RequestID: "video-final", BillingType: service.BillingTypePoints, APIKeyID: keyID, UserID: owner.ID, Model: "video", MediaType: "video", PointsReservationID: "video-hold", PointsGroupID: groupID, PointsPerUSD: rate, PointsCostUSD: 0.1})
		require.NoError(t, err)
		require.NoError(t, videos.FinishOpenPlatformVideo(ctx, "video-hold", "settled"))
		fresh := repository.NewUsageBillingRepository(client, db).(service.OpenPlatformVideoRepository)
		_, err = fresh.FindOpenPlatformVideo(appCtx, scope, "upstream-video")
		require.NoError(t, err)
		restored, err = fresh.ClaimOpenPlatformVideo(ctx)
		require.NoError(t, err)
		require.Nil(t, restored)
		_, err = users.ReservePoints(appCtx, "video-failed", owner.ID, keyID, groupID, 0.1)
		require.NoError(t, err)
		task.ReservationID = "video-failed"
		require.NoError(t, videos.BeginOpenPlatformVideo(appCtx, task))
		require.NoError(t, videos.AcceptOpenPlatformVideo(ctx, "video-failed", "failed-video", task.Pending))
		require.NoError(t, videos.FinishOpenPlatformVideo(ctx, "video-failed", "failed"))
		held, err = hub.Wallet(ctx, app.ID, merchant.ID)
		require.NoError(t, err)
		require.Equal(t, "0.00000000", held.Reserved)

		// 模拟渠道已接受、进程中断及待结算命令落盘。
		_, err = users.ReservePoints(appCtx, "video-replay", owner.ID, keyID, groupID, 0.02)
		require.NoError(t, err)
		task.ReservationID = "video-replay"
		require.NoError(t, videos.BeginOpenPlatformVideo(appCtx, task))
		require.NoError(t, videos.AcceptOpenPlatformVideo(ctx, task.ReservationID, "replay-video", task.Pending))
		cmd := &service.UsageBillingCommand{RequestID: "video-replayed", BillingType: service.BillingTypePoints, APIKeyID: keyID, UserID: owner.ID, Model: "video", MediaType: "video", PointsReservationID: task.ReservationID, PointsGroupID: groupID, PointsPerUSD: rate, PointsCostUSD: 0.01}
		cmd.Normalize()
		raw, err := json.Marshal(cmd)
		require.NoError(t, err)
		_, err = db.ExecContext(ctx, "UPDATE points_reservations SET state='pending',command=$2::jsonb WHERE id=$1", task.ReservationID, string(raw))
		require.NoError(t, err)
		restored, err = fresh.ClaimOpenPlatformVideo(ctx)
		require.NoError(t, err)
		require.NotNil(t, restored.Command)
		require.Equal(t, 0.01, restored.Command.PointsCostUSD)
		_, err = billing.Apply(ctx, restored.Command)
		require.NoError(t, err)
		_, err = billing.Apply(ctx, restored.Command)
		require.NoError(t, err)
		require.NoError(t, fresh.FinishOpenPlatformVideo(ctx, task.ReservationID, "settled"))

		// 未知提交只能由管理员按当前应用核对，重复请求只释放一次。
		_, err = users.ReservePoints(appCtx, "video-unknown", owner.ID, keyID, groupID, 0.02)
		require.NoError(t, err)
		task.ReservationID = "video-unknown"
		require.NoError(t, videos.BeginOpenPlatformVideo(appCtx, task))
		resolution := service.OpenPlatformVideoResolution{FailureConfirmed: true, Reason: "供应商后台确认未创建"}
		require.Error(t, hub.ResolveVideo(ctx, other.ID, task.ReservationID, resolution))
		require.NoError(t, hub.ResolveVideo(ctx, app.ID, task.ReservationID, resolution))
		require.NoError(t, hub.ResolveVideo(ctx, app.ID, task.ReservationID, resolution))
		require.Error(t, hub.ResolveVideo(ctx, app.ID, task.ReservationID, service.OpenPlatformVideoResolution{TaskID: "unexpected", Reason: "修改原核对结果"}))
		held, err = hub.Wallet(ctx, app.ID, merchant.ID)
		require.NoError(t, err)
		require.Equal(t, "0.00000000", held.Reserved)

		_, err = users.ReservePoints(appCtx, "video-attach", owner.ID, keyID, groupID, 0.02)
		require.NoError(t, err)
		task.ReservationID = "video-attach"
		require.NoError(t, videos.BeginOpenPlatformVideo(appCtx, task))
		resolution = service.OpenPlatformVideoResolution{TaskID: "attached-video", Reason: "供应商后台取得真实任务"}
		require.NoError(t, hub.ResolveVideo(ctx, app.ID, task.ReservationID, resolution))
		require.NoError(t, hub.ResolveVideo(ctx, app.ID, task.ReservationID, resolution))
		restored, err = fresh.ClaimOpenPlatformVideo(ctx)
		require.NoError(t, err)
		require.Equal(t, "attached-video", restored.TaskID)
		require.NoError(t, fresh.FinishOpenPlatformVideo(ctx, task.ReservationID, "failed"))
		tasks, err := hub.VideoRecoveryTasks(ctx, app.ID, "")
		require.NoError(t, err)
		require.Len(t, tasks, 5)
	})

	t.Run("实时通话重启结算与冻结释放", func(t *testing.T) {
		configured, err := hub.Application(ctx, app.ID, owner.ID)
		require.NoError(t, err)
		keyID, groupID := *configured.InferenceKeyID, *configured.InferenceGroupID
		scope := service.OpenPlatformBillingScope{AppID: app.ID, OwnerID: owner.ID, WalletID: sub.ID, ExternalUserID: external}
		appCtx := service.WithOpenPlatformBilling(ctx, scope)
		users := repository.NewUserRepository(client, db).(service.PointsRepository)
		billing := repository.NewUsageBillingRepository(client, db)
		type liveStore interface {
			SaveOpenPlatformLive(context.Context, *service.OpenPlatformLiveCharge) error
			ClaimOpenPlatformLive(context.Context) (*service.OpenPlatformLiveCharge, error)
			FinishOpenPlatformLive(context.Context, string) error
		}
		store := billing.(liveStore)
		price := 60.0
		for _, seconds := range []int{5, 7} {
			before, err := hub.Wallet(ctx, app.ID, merchant.ID)
			require.NoError(t, err)
			id := fmt.Sprintf("live-test-%d", seconds)
			rate, err := users.ReservePoints(appCtx, id, owner.ID, keyID, groupID, 0.1)
			require.NoError(t, err)
			start := time.Now().Add(-time.Minute).Truncate(time.Microsecond)
			require.NoError(t, store.SaveOpenPlatformLive(ctx, &service.OpenPlatformLiveCharge{
				ReservationID: id, UserID: owner.ID, KeyID: keyID, GroupID: groupID,
				ExchangeRate: rate, Model: "live-test", Price: speech.Model{PointsPerMinute: &price},
				StartedAt: start, ExpiresAt: start.Add(30 * time.Second),
			}))
			_, err = db.ExecContext(ctx, "UPDATE open_platform_live_sessions SET observed_at=$2 WHERE reservation_id=$1", id, start.Add(time.Duration(seconds)*time.Second))
			require.NoError(t, err)
			require.NoError(t, users.ReleasePoints(ctx, id))
			held, err := hub.Wallet(ctx, app.ID, merchant.ID)
			require.NoError(t, err)
			require.Equal(t, "10.00000000", held.Reserved)
			fresh := repository.NewUsageBillingRepository(client, db).(liveStore)
			charge, err := fresh.ClaimOpenPlatformLive(ctx)
			require.NoError(t, err)
			require.NotNil(t, charge)
			require.Equal(t, id, charge.ReservationID)
			require.Equal(t, float64(seconds), charge.EndedAt.Sub(charge.StartedAt).Seconds())
			points, err := charge.Price.DurationPoints(0, charge.EndedAt.Sub(charge.StartedAt).Seconds())
			require.NoError(t, err)
			require.Equal(t, float64(max(seconds, 6)), points)
			command := &service.UsageBillingCommand{RequestID: "live:" + id, APIKeyID: keyID, UserID: owner.ID,
				Model: charge.Model, BillingType: service.BillingTypePoints, MediaType: "audio",
				PointsReservationID: id, PointsGroupID: groupID, PointsPerUSD: rate, SpeechPoints: &points}
			_, err = billing.Apply(ctx, command)
			require.NoError(t, err)
			_, err = billing.Apply(ctx, command)
			require.NoError(t, err)
			require.NoError(t, fresh.FinishOpenPlatformLive(ctx, id))
			final, err := hub.Wallet(ctx, app.ID, merchant.ID)
			require.NoError(t, err)
			require.Equal(t, "0.00000000", final.Reserved)
			previousBalance, err := decimal.NewFromString(before.Balance)
			require.NoError(t, err)
			require.Equal(t, previousBalance.Sub(decimal.NewFromFloat(points)).StringFixed(8), final.Balance)
		}
	})

	t.Run("充值并发入账及回调持久化", func(t *testing.T) {
		config := service.NewPaymentConfigService(client, nil, []byte("0123456789abcdef0123456789abcdef"))
		pay := service.NewPaymentService(client, nil, nil, nil, nil, config, nil, nil, nil)
		hook, err := pay.SaveOpenPlatformWebhook(ctx, app.ID, "https://example.com/billing", true)
		require.NoError(t, err)
		require.NotEmpty(t, hook.Secret)
		publicHook, err := hub.Webhook(ctx, app.ID)
		require.NoError(t, err)
		require.Empty(t, publicHook.Secret)
		pkg, err := hub.SavePackage(ctx, 0, service.OpenPlatformPackage{Name: "充值测试", Price: "10", Currency: "CNY", Points: "100", Enabled: true})
		require.NoError(t, err)
		order, err := client.PaymentOrder.Create().SetUserID(owner.ID).SetUserEmail(owner.Email).SetUserName("测试用户").
			SetAmount(10).SetPayAmount(10).SetRechargeCode("app-recharge").SetOutTradeNo("app-recharge-no").
			SetPaymentType(payment.TypeAlipay).SetPaymentTradeNo("provider-trade").SetOrderType("app_points").
			SetStatus(service.OrderStatusPaid).SetPaidAt(time.Now()).SetExpiresAt(time.Now().Add(time.Hour)).
			SetClientIP("127.0.0.1").SetSrcHost("example.com").Save(ctx)
		require.NoError(t, err)
		_, err = db.ExecContext(ctx, "INSERT INTO open_platform_recharge_orders(order_id,app_id,package_id,package_name,merchant_order_no,currency,points,site_origin) VALUES($1,$2,$3,$4,'recharge-idempotent','CNY',100,'https://example.com')", order.ID, app.ID, pkg.ID, pkg.Name)
		require.NoError(t, err)
		before, err := hub.Wallet(ctx, app.ID, 0)
		require.NoError(t, err)
		var group sync.WaitGroup
		for i := 0; i < 4; i++ {
			group.Add(1)
			go func() { defer group.Done(); _ = pay.RetryFulfillment(ctx, order.ID) }()
		}
		group.Wait()
		got, err := hub.RechargeOrder(ctx, app.ID, order.ID, "")
		require.NoError(t, err)
		require.Equal(t, service.OrderStatusCompleted, got.Status)
		require.NotNil(t, got.CreditedAt)
		after, err := hub.Wallet(ctx, app.ID, 0)
		require.NoError(t, err)
		require.NotEqual(t, before.Balance, after.Balance)
		var count int
		require.NoError(t, db.QueryRowContext(ctx, "SELECT count(*) FROM open_platform_ledger WHERE app_id=$1 AND kind='recharge' AND reference_id=$2", app.ID, fmt.Sprint(order.ID)).Scan(&count))
		require.Equal(t, 1, count)
		require.NoError(t, db.QueryRowContext(ctx, "SELECT count(*) FROM payment_audit_logs WHERE order_id=$1 AND action='RECHARGE_RETRY'", fmt.Sprint(order.ID)).Scan(&count))
		require.Equal(t, 1, count)
		deliveries, err := hub.Deliveries(ctx, app.ID, 0)
		require.NoError(t, err)
		require.Len(t, deliveries, 1)
		require.Equal(t, 0, deliveries[0].Attempts)
		require.Equal(t, "pending", deliveries[0].Status)
		_, err = pay.SaveOpenPlatformWebhook(ctx, app.ID, "https://example.com/billing", false)
		require.NoError(t, err)
		deliveries, err = hub.Deliveries(ctx, app.ID, 0)
		require.NoError(t, err)
		require.Equal(t, "cancelled", deliveries[0].Status)
	})

	for _, targeted := range []bool{false, true} {
		t.Run(fmt.Sprintf("退款冻结及重启查单/子钱包=%t", targeted), func(t *testing.T) {
			var target int64
			suffix := fmt.Sprint(targeted)
			if targeted {
				m, e := hub.CreateAccount(ctx, app.ID, service.OpenPlatformAccountInput{ExternalUserID: uuid.NewString()})
				require.NoError(t, e)
				target = m.ID
				_, e = hub.SetAccountEnabled(ctx, app.ID, target, false)
				require.NoError(t, e)
			}
			var succeeded atomic.Bool
			var refunds, refundCents atomic.Int32
			refundCents.Store(1000)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				if r.Method == http.MethodPost && r.URL.Path == "/v1/refunds" {
					refunds.Add(1)
					require.NoError(t, r.ParseForm())
					require.Equal(t, "pi_open_platform", r.Form.Get("payment_intent"))
					require.Equal(t, fmt.Sprint(refundCents.Load()), r.Form.Get("amount"))
					fmt.Fprintf(w, `{"id":"re_open_platform","object":"refund","status":"pending","amount":%d,"currency":"cny"}`, refundCents.Load())
					return
				}
				if r.Method == http.MethodGet && r.URL.Path == "/v1/refunds/re_open_platform" {
					status := "pending"
					if succeeded.Load() {
						status = "succeeded"
					}
					fmt.Fprintf(w, `{"id":"re_open_platform","object":"refund","status":%q,"amount":%d,"currency":"cny"}`, status, refundCents.Load())
					return
				}
				t.Errorf("意外支付请求 %s %s", r.Method, r.URL.Path)
				w.WriteHeader(400)
			}))
			defer server.Close()
			previous := stripe.GetBackend(stripe.APIBackend)
			stripe.SetBackend(stripe.APIBackend, stripe.GetBackendWithConfig(stripe.APIBackend, &stripe.BackendConfig{URL: stripe.String(server.URL), HTTPClient: server.Client(), MaxNetworkRetries: stripe.Int64(0)}))
			defer stripe.SetBackend(stripe.APIBackend, previous)
			config := service.NewPaymentConfigService(client, nil, []byte("0123456789abcdef0123456789abcdef"))
			pay := service.NewPaymentService(client, nil, openPlatformTestLoadBalancer{}, nil, nil, config, nil, nil, nil)
			pkg, err := hub.SavePackage(ctx, 0, service.OpenPlatformPackage{Name: "退款套餐", Price: "10", Currency: "CNY", Points: "100", Enabled: true})
			require.NoError(t, err)
			inst, err := client.PaymentProviderInstance.Create().SetName("退款测试" + suffix).SetProviderKey("stripe").SetConfig("{}").SetSupportedTypes("stripe").SetEnabled(true).SetRefundEnabled(true).Save(ctx)
			require.NoError(t, err)
			order, err := client.PaymentOrder.Create().SetUserID(owner.ID).SetUserEmail(owner.Email).SetUserName("退款测试").
				SetAmount(10).SetPayAmount(10).SetRechargeCode("refund-app-order" + suffix).SetOutTradeNo("refund-app-order" + suffix).
				SetPaymentType("stripe").SetPaymentTradeNo("pi_open_platform").SetOrderType("app_points").
				SetStatus(service.OrderStatusPaid).SetPaidAt(time.Now()).SetExpiresAt(time.Now().Add(time.Hour)).
				SetClientIP("127.0.0.1").SetSrcHost("example.com").SetProviderInstanceID(fmt.Sprint(inst.ID)).Save(ctx)
			require.NoError(t, err)
			_, err = db.ExecContext(ctx, `INSERT INTO open_platform_recharge_orders(order_id,app_id,package_id,package_name,merchant_order_no,currency,points,site_origin)
   VALUES($1,$2,$3,$4,$5,'CNY',100,'https://example.com')`, order.ID, app.ID, pkg.ID, pkg.Name, "refund-order"+suffix)
			require.NoError(t, err)
			if targeted {
				_, err = db.ExecContext(ctx, "UPDATE open_platform_recharge_orders SET target_merchant_id=$1 WHERE order_id=$2", target, order.ID)
			}
			require.NoError(t, err)
			require.NoError(t, pay.RetryFulfillment(ctx, order.ID))
			if targeted {
				wait, e := hub.RechargeOrder(ctx, app.ID, order.ID, "")
				require.NoError(t, e)
				require.True(t, wait.AllocationPending)
				_, e = hub.SetAccountEnabled(ctx, app.ID, target, true)
				require.NoError(t, e)
				wait, e = pay.VerifyOpenPlatformRecharge(ctx, app.ID, order.ID)
				require.NoError(t, e)
				require.False(t, wait.AllocationPending)
				var count int
				require.NoError(t, db.QueryRowContext(ctx, "SELECT count(*) FROM open_platform_transfers WHERE merchant_id=$1", target).Scan(&count))
				require.Equal(t, 1, count)
				report, err := hub.AccountPoints(ctx, owner.ID, app.ID, 0, 0)
				require.NoError(t, err)
				require.NotEmpty(t, report.Transfers)
				older, e := hub.AccountPoints(ctx, owner.ID, app.ID, 0, report.Transfers[0].ID)
				require.NoError(t, e)
				for _, row := range older.Transfers {
					require.NotEqual(t, target, row.MerchantID)
				}
				foreign, e := hub.AccountPoints(ctx, owner.ID, 0, 0, 0)
				require.NoError(t, e)
				require.Empty(t, foreign.Transfers)
				require.Equal(t, target, report.Transfers[0].MerchantID)
				require.Equal(t, "allocate", report.Transfers[0].Direction)
			}
			balance, err := hub.Wallet(ctx, app.ID, target)
			require.NoError(t, err)
			result, err := pay.RefundOpenPlatformRecharge(ctx, order.ID, "测试恢复退款")
			require.NoError(t, err)
			require.False(t, result.Success)
			held, err := hub.Wallet(ctx, app.ID, target)
			require.NoError(t, err)
			require.Equal(t, "100.00000000", held.Reserved)
			require.Equal(t, balance.Balance, held.Balance)
			var audits int
			require.NoError(t, db.QueryRowContext(ctx, "SELECT count(*) FROM payment_audit_logs WHERE order_id=$1 AND action='REFUND_PENDING'", fmt.Sprint(order.ID)).Scan(&audits))
			require.Equal(t, 1, audits)
			restarted := service.NewPaymentService(client, nil, openPlatformTestLoadBalancer{}, nil, nil, config, nil, nil, nil)
			result, err = restarted.QueryAndFinalizeRefund(ctx, order.ID)
			require.NoError(t, err)
			require.False(t, result.Success)
			succeeded.Store(true)
			result, err = restarted.QueryAndFinalizeRefund(ctx, order.ID)
			require.NoError(t, err)
			require.True(t, result.Success)
			_, err = restarted.QueryAndFinalizeRefund(ctx, order.ID)
			require.Error(t, err)
			require.Equal(t, int32(1), refunds.Load())
			final, err := hub.Wallet(ctx, app.ID, target)
			require.NoError(t, err)
			require.Equal(t, "0.00000000", final.Reserved)
			require.Equal(t, balance.Balance, decimal.RequireFromString(final.Balance).Add(decimal.NewFromInt(100)).StringFixed(8))
			stored, err := client.PaymentOrder.Get(ctx, order.ID)
			require.NoError(t, err)
			require.Equal(t, service.OrderStatusRefunded, stored.Status)
			if !targeted {
				before, e := hub.AccountPoints(ctx, owner.ID, 0, 0, 0)
				require.NoError(t, e)
				personal, e := client.PaymentOrder.Create().SetUserID(owner.ID).SetUserEmail(owner.Email).SetUserName("个人积分").
					SetAmount(30).SetPayAmount(30).SetRechargeCode("personal-001").SetOutTradeNo("personal-001").
					SetPaymentType("wxpay").SetPaymentTradeNo("pi_open_platform").SetOrderType("personal_points").
					SetStatus(service.OrderStatusPaid).SetPaidAt(time.Now()).SetExpiresAt(time.Now().Add(time.Hour)).
					SetClientIP("127.0.0.1").SetSrcHost("example.com").SetProviderInstanceID(fmt.Sprint(inst.ID)).Save(ctx)
				require.NoError(t, e)
				_, e = db.ExecContext(ctx, `INSERT INTO personal_points_orders(order_id,owner_id,request_no,package_id,package_name,points,quantity) VALUES($1,$2,'personal-order-001',$3,$4,300,3)`, personal.ID, owner.ID, pkg.ID, pkg.Name)
				require.NoError(t, e)
				require.NoError(t, pay.RetryFulfillment(ctx, personal.ID))
				require.Error(t, pay.RetryFulfillment(ctx, personal.ID))
				report, e := hub.AccountPoints(ctx, owner.ID, 0, 0, 0)
				require.NoError(t, e)
				require.Equal(t, "300", decimal.RequireFromString(report.Recharged).String())
				require.Equal(t, "300", decimal.RequireFromString(report.Available).Sub(decimal.RequireFromString(before.Available)).String())
				_, e = pay.PersonalStatus(ctx, owner.ID+1, personal.ID, true)
				require.Error(t, e)
				history, e := hub.PersonalHistory(ctx, owner.ID, 0)
				require.NoError(t, e)
				require.Len(t, history, 1)
				require.Equal(t, personal.ID, history[0].ID)
				require.Empty(t, history[0].QR)
				require.EqualValues(t, 3, history[0].Quantity)
				quantity := int64(3)
				replay, e := pay.CreatePersonalCheckout(ctx, owner.ID, service.PersonalCheckout{Quantity: &quantity, PackageID: pkg.ID, Number: "personal-order-001", Price: "10.00", Points: "100.00000000", Method: "wxpay"}, "127.0.0.1")
				require.NoError(t, e)
				require.Equal(t, personal.ID, replay.ID)
				_, e = pay.CreatePersonalCheckout(ctx, owner.ID, service.PersonalCheckout{PackageID: pkg.ID, Number: "personal-order-001", Price: "30.00", Points: "300.00000000", Method: "wxpay"}, "127.0.0.1")
				require.Error(t, e)
				_, e = pay.CreatePersonalCheckout(ctx, owner.ID, service.PersonalCheckout{Quantity: &quantity, PackageID: pkg.ID, Number: "personal-order-001", Price: "0.01", Points: "100.00000000", Method: "wxpay"}, "127.0.0.1")
				require.Error(t, e)
				_, e = client.PaymentOrder.UpdateOneID(personal.ID).SetPaymentType("stripe").Save(ctx)
				require.NoError(t, e)
				refundCents.Store(3000)
				plan, early, e := pay.PrepareRefund(ctx, personal.ID, 0, "个人积分退款", false, true)
				require.NoError(t, e)
				require.Nil(t, early)
				_, e = pay.ExecuteRefund(ctx, plan)
				require.NoError(t, e)
				_, e = pay.QueryAndFinalizeRefund(ctx, personal.ID)
				require.NoError(t, e)
				restored, e := hub.AccountPoints(ctx, owner.ID, 0, 0, 0)
				require.NoError(t, e)
				require.Equal(t, before.Available, restored.Available)
				require.Equal(t, before.Recharged, restored.Recharged)
				unchanged, e := hub.Wallet(ctx, app.ID, 0)
				require.NoError(t, e)
				require.Equal(t, final.Balance, unchanged.Balance)
			}
		})
	}
	t.Run("套餐标价和人民币上架", func(t *testing.T) {
		pkg, err := hub.SavePackagePricing(ctx, 0, "10.00", "1000")
		require.NoError(t, err)
		require.Equal(t, "CNY", pkg.Currency)
		require.Equal(t, "1,000 积分", pkg.Name)
		require.False(t, pkg.Enabled)
		_, err = hub.SetPackageEnabled(ctx, pkg.ID, true)
		require.NoError(t, err)
		edited, err := hub.SavePackagePricing(ctx, pkg.ID, "11.25", "1200")
		require.NoError(t, err)
		require.True(t, edited.Enabled)
		require.Equal(t, "11.25", edited.Price)
		_, err = hub.SavePackagePricing(ctx, pkg.ID, "1.001", "100")
		require.Error(t, err)
		_, err = hub.SavePackage(ctx, 0, service.OpenPlatformPackage{Name: "非法新套餐", Price: "1.25", Points: "10", Currency: "USD", Enabled: true})
		require.Error(t, err)
		var legacyID int64
		err = db.QueryRowContext(ctx, "INSERT INTO open_platform_recharge_packages(name,price,currency,points,enabled) VALUES('旧套餐',1.25,'USD',10,true) RETURNING id").Scan(&legacyID)
		require.NoError(t, err)
		legacy, err := hub.Package(ctx, legacyID)
		require.NoError(t, err)
		_, err = hub.SetPackageEnabled(ctx, legacy.ID, true)
		require.Error(t, err)
		list, err := hub.Packages(ctx, false, 0)
		require.NoError(t, err)
		require.Contains(t, list, edited)
		require.NotContains(t, list, legacy)
	})

	t.Run("第三方实付等于套餐标价并取得二维码", func(t *testing.T) {
		var calls atomic.Int32
		upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/mapi.php":
				assert.NoError(t, r.ParseForm())
				assert.Equal(t, "10.00", r.Form.Get("money"))
				calls.Add(1)
				_, _ = fmt.Fprint(w, `{"code":1,"trade_no":"upstream-order","qrcode":"https://example.com/qr"}`)
			case "/api.php":
				_, _ = fmt.Fprintf(w, `{"code":1,"status":"1","money":"10.00","trade_no":"upstream-order","out_trade_no":%q}`, r.URL.Query().Get("out_trade_no"))
			default:
				http.NotFound(w, r)
			}
		}))
		defer upstream.Close()
		key := []byte("0123456789abcdef0123456789abcdef")
		settings := repository.NewSettingRepository(client)
		require.NoError(t, settings.SetMultiple(ctx, map[string]string{
			service.SettingPaymentEnabled: "true", service.SettingEnabledPaymentTypes: "alipay",
			service.SettingRechargeFeeRate: "6", service.SettingSubscriptionUSDToCNYRate: "7",
			service.SettingPaymentVisibleMethodAlipayEnabled: "true",
			service.SettingPaymentVisibleMethodAlipaySource:  service.VisibleMethodSourceEasyPayAlipay,
		}))
		cfg := service.NewPaymentConfigService(client, settings, key)
		configJSON, err := json.Marshal(map[string]string{"pid": "merchant-1", "pkey": "test-only", "apiBase": upstream.URL,
			"notifyUrl": "https://example.com/notify", "returnUrl": "https://example.com/return", "currency": "CNY"})
		require.NoError(t, err)
		encoded, err := payment.Encrypt(string(configJSON), key)
		require.NoError(t, err)
		inst, err := client.PaymentProviderInstance.Create().SetProviderKey(payment.TypeEasyPay).SetName("模拟支付").
			SetConfig(encoded).SetSupportedTypes("alipay").SetPaymentMode("qrcode").SetEnabled(true).
			SetLimits(`{"alipay":{"singleMin":5,"singleMax":15}}`).Save(ctx)
		require.NoError(t, err)
		pay := service.NewPaymentService(client, payment.NewRegistry(), payment.NewDefaultLoadBalancer(client, key), nil, nil, cfg, repository.NewUserRepository(client, db), nil, nil)
		pkg, err := hub.SavePackagePricing(ctx, 0, "10.00", "1000")
		require.NoError(t, err)
		_, err = hub.SetPackageEnabled(ctx, pkg.ID, true)
		require.NoError(t, err)
		methods, err := pay.OpenPlatformPaymentMethods(ctx, pkg.ID)
		require.NoError(t, err)
		require.Equal(t, []service.OpenPlatformPaymentMethod{{Method: "alipay", Currency: "CNY"}}, methods)
		input := service.OpenPlatformRechargeInput{Number: "mock-cny-recharge", PackageID: pkg.ID, Method: "alipay", ExternalUserID: "客户-001"}
		request := service.CreateOrderRequest{ClientIP: "127.0.0.1", SrcHost: "example.com", SrcURL: "https://example.com"}
		order, err := pay.CreateOpenPlatformRecharge(ctx, app, input, request, true)
		require.NoError(t, err)
		require.Equal(t, "10.00", decimal.RequireFromString(order.PayAmount).StringFixed(2))
		require.NoError(t, settings.SetMultiple(ctx, map[string]string{service.SettingPaymentAPIOnly: "true"}))
		_, err = pay.CreateOpenPlatformRecharge(ctx, app, input, request, false)
		require.Equal(t, "PAYMENT_API_ONLY", infraerrors.FromError(err).Reason)
		require.EqualValues(t, 1, calls.Load())
		checkout, err := url.Parse(order.CheckoutURL)
		require.NoError(t, err)
		display, err := pay.ResolveOpenPlatformCheckout(ctx, checkout.Query().Get("ticket"), false, false, "")
		require.NoError(t, err)
		require.Contains(t, string(display.Payment), "https://example.com/qr")
		require.Equal(t, "10.00", decimal.RequireFromString(display.PayAmount).StringFixed(2))
		_, err = hub.SavePackagePricing(ctx, pkg.ID, "20.00", "200")
		require.NoError(t, err)
		methods, err = pay.OpenPlatformPaymentMethods(ctx, pkg.ID)
		require.NoError(t, err)
		require.Empty(t, methods)
		replayed, err := pay.CreateOpenPlatformRecharge(ctx, app, input, request, true)
		require.NoError(t, err)
		require.Equal(t, order.ID, replayed.ID)
		require.Equal(t, order.Points, replayed.Points)
		require.EqualValues(t, 1, calls.Load())
		before, err := hub.Wallet(ctx, app.ID, 0)
		require.NoError(t, err)
		for range 2 {
			credited, err := pay.VerifyOpenPlatformRecharge(ctx, app.ID, order.ID)
			require.NoError(t, err)
			require.NotNil(t, credited.CreditedAt)
		}
		after, err := hub.Wallet(ctx, app.ID, 0)
		require.NoError(t, err)
		require.Equal(t, "1000", decimal.RequireFromString(after.Balance).Sub(decimal.RequireFromString(before.Balance)).String())
		_, err = client.PaymentProviderInstance.UpdateOneID(inst.ID).SetEnabled(false).Save(ctx)
		require.NoError(t, err)
		methods, err = pay.OpenPlatformPaymentMethods(ctx, 0)
		require.NoError(t, err)
		require.Empty(t, methods)
	})

	t.Run("同资产消费返利冻结限额与并发领取", func(t *testing.T) {
		_, err := db.ExecContext(ctx, `INSERT INTO user_affiliates(user_id,inviter_id,aff_code) VALUES
			($1,NULL,'rebate-outer'),($2,$1,'rebate-owner')`, outsider.ID, owner.ID)
		require.NoError(t, err)
		_, err = db.ExecContext(ctx, `INSERT INTO settings(key,value,updated_at)
			VALUES ('affiliate_enabled','true',now()),('affiliate_rebate_rate','20',now()),
			('affiliate_rebate_freeze_hours','1',now()),('affiliate_points_per_invitee_cap','25',now())
			ON CONFLICT(key) DO UPDATE SET value=excluded.value`)
		require.NoError(t, err)
		_, err = db.ExecContext(ctx, "UPDATE users SET balance=10 WHERE id=$1", child.ID)
		require.NoError(t, err)
		billing := repository.NewUsageBillingRepository(client, db)
		cmd := &service.UsageBillingCommand{RequestID: "rebate-overdraft", APIKeyID: 9900, UserID: child.ID, BalanceCost: 12}
		first, err := billing.Apply(ctx, cmd)
		require.NoError(t, err)
		require.True(t, first.BalanceOverdrafted)
		replay, err := billing.Apply(ctx, cmd)
		require.NoError(t, err)
		require.False(t, replay.Applied)
		_, err = db.ExecContext(ctx, `INSERT INTO points_ledger(user_id,operation_id,kind,amount,balance_after,request_id,api_key_id)
			VALUES ($1,'rebate-personal','usage',-100,0,'rebate-personal',9900),($1,'rebate-capped','usage',-100,0,'rebate-capped',9900)`, child.ID)
		require.NoError(t, err)
		subWallet, err := hub.Wallet(ctx, app.ID, merchant.ID)
		require.NoError(t, err)
		_, err = db.ExecContext(ctx, `INSERT INTO open_platform_ledger(app_id,wallet_id,kind,amount,balance_after,reference_id)
			VALUES ($1,$2,'usage',-100,0,'rebate-submerchant'),($1,$3,'usage',-100,0,'rebate-shared')`, app.ID, subWallet.ID, wallet.ID)
		require.NoError(t, err)
		pay := service.NewPaymentService(client, nil, nil, nil, nil, nil, nil, nil, nil)
		require.NoError(t, pay.ProcessAffiliateUsageRebates(ctx))
		require.NoError(t, pay.ProcessAffiliateUsageRebates(ctx))
		repo := repository.NewAffiliateRepository(client, db)
		affiliate := service.NewAffiliateService(repo, nil, nil, nil)
		detail, err := affiliate.GetAffiliateDetail(ctx, owner.ID)
		require.NoError(t, err)
		require.InDelta(t, 2, detail.AffFrozenQuota, 0.000001)
		require.Equal(t, "25.00000000", detail.Points.Frozen)
		outer, err := affiliate.GetAffiliateDetail(ctx, outsider.ID)
		require.NoError(t, err)
		require.Equal(t, "20.00000000", outer.Points.Frozen)
		_, err = affiliate.ClaimAffiliatePoints(ctx, owner.ID)
		require.ErrorIs(t, err, service.ErrAffiliateQuotaEmpty)
		_, err = db.ExecContext(ctx, "UPDATE affiliate_usage_rebates SET available_at=now()-interval '1 second' WHERE asset='points'")
		require.NoError(t, err)
		var claimed atomic.Int32
		var workers sync.WaitGroup
		for range 2 {
			workers.Go(func() {
				amount, err := affiliate.ClaimAffiliatePoints(ctx, owner.ID)
				if err == nil {
					assert.Equal(t, "25.00000000", amount)
					claimed.Add(1)
				} else {
					assert.ErrorIs(t, err, service.ErrAffiliateQuotaEmpty)
				}
			})
		}
		workers.Wait()
		require.EqualValues(t, 1, claimed.Load())
		var personalPoints string
		require.NoError(t, db.QueryRowContext(ctx, "SELECT points_balance::text FROM users WHERE id=$1", owner.ID).Scan(&personalPoints))
		require.Equal(t, "25.00000000", personalPoints)
		records, total, err := affiliate.AdminListRebateRecords(ctx, service.AffiliateRecordFilter{Search: "rebate-overdraft"})
		require.NoError(t, err)
		require.EqualValues(t, 1, total)
		require.Equal(t, "balance", records[0].Asset)
		require.Equal(t, "usage", records[0].Source)
		require.Equal(t, "rebate-overdraft", records[0].UsageRequestID)

	})

	t.Run("第三方账号的专属积分分组与钱包", func(t *testing.T) {
		shared, err := hub.CreateApplication(ctx, service.OpenPlatformApplicationInput{OwnerID: owner.ID, Name: "共享钱包", Mode: "shared"}, true)
		require.NoError(t, err)
		appKey, err := hub.IssueKey(ctx, other.ID, "服务端", []string{"inference", "merchants:manage"})
		require.NoError(t, err)

		public, err := client.Group.Create().SetName("公开积分组").SetPlatform("openai").SetAllowPointsBilling(true).SetPointsPerUsd(100).Save(ctx)
		require.NoError(t, err)
		group, err := client.Group.Create().SetName("专属积分组").SetPlatform("openai").SetIsExclusive(true).SetAllowPointsBilling(true).SetPointsPerUsd(100).Save(ctx)
		require.NoError(t, err)
		require.Error(t, hub.SetInferenceGroup(ctx, other.ID, group.ID))
		_, err = db.ExecContext(ctx, "INSERT INTO user_allowed_groups(user_id,group_id) VALUES($1,$2)", owner.ID, group.ID)
		require.NoError(t, err)
		require.Error(t, hub.SetInferenceGroup(ctx, shared.ID, public.ID))
		require.NoError(t, hub.SetInferenceGroup(ctx, shared.ID, group.ID))
		sharedKey, err := hub.IssueKey(ctx, shared.ID, "共享模式密钥", []string{"inference"})
		require.NoError(t, err)
		_, sharedScope, err := hub.InferenceIdentity(ctx, sharedKey.Secret, external)
		require.NoError(t, err)
		sharedWallet, err := hub.Wallet(ctx, shared.ID, 0)
		require.NoError(t, err)
		require.Equal(t, sharedWallet.ID, sharedScope.WalletID)
		require.Equal(t, external, sharedScope.ExternalUserID)

		input := service.OpenPlatformAccountInput{ExternalUserID: external}
		_, err = hub.CreateAccount(ctx, shared.ID, input)
		require.Error(t, err)
		_, err = hub.CreateAccount(ctx, app.ID, input)
		require.Error(t, err)
		require.Error(t, hub.SetInferenceGroup(ctx, other.ID, public.ID))
		groups, err := hub.AccountGroups(ctx, other.ID)
		require.NoError(t, err)
		require.Empty(t, groups)
		input.APIKey = &service.OpenPlatformAccountKeyInput{Name: "客户端", GroupID: public.ID}
		_, err = hub.CreateAccount(ctx, other.ID, input)
		require.ErrorIs(t, err, service.ErrGroupNotAllowed)
		rows, err := hub.Accounts(ctx, other.ID, 0)
		require.NoError(t, err)
		require.Empty(t, rows)

		require.NoError(t, hub.SetInferenceGroup(ctx, other.ID, group.ID))
		groups, err = hub.AccountGroups(ctx, other.ID)
		require.NoError(t, err)
		require.Len(t, groups, 1)
		require.Equal(t, group.ID, groups[0].ID)
		input.APIKey.GroupID = group.ID
		userCount, err := client.User.Query().Count(ctx)
		require.NoError(t, err)
		previousMode := gin.Mode()
		gin.SetMode(gin.TestMode)
		t.Cleanup(func() { gin.SetMode(previousMode) })
		router := gin.New()
		pass := func(c *gin.Context) { c.Next() }
		payment := service.NewPaymentService(client, nil, nil, nil, nil, nil, nil, nil, nil)
		handler.NewPaymentHandler(payment, nil).RegisterOpenPlatform(router.Group("/api/v1"), pass, pass, pass, pass, pass, pass, pass, pass)
		cfg := &config.Config{RunMode: config.RunModeStandard}
		keysService := service.NewAPIKeyService(repository.NewAPIKeyRepository(client, db), nil, nil, nil, nil, nil, cfg)
		gateway := middleware.WithOpenPlatformGateway(middleware.NewAPIKeyAuthMiddleware(keysService, nil, cfg), hub, keysService, nil, cfg)
		router.GET("/v1/models", gin.HandlerFunc(gateway), func(c *gin.Context) {
			actual, ok := service.OpenPlatformBillingFromContext(c.Request.Context())
			require.True(t, ok)
			require.Equal(t, group.ID, actual.AccountGroupID)
			c.Status(http.StatusOK)
		})
		request := func(method, path, secret string, body []byte) *httptest.ResponseRecorder {
			req := httptest.NewRequest(method, path, bytes.NewReader(body))
			req.Header.Set("Authorization", "Bearer "+secret)
			req.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)
			return rec
		}
		body, err := json.Marshal(input)
		require.NoError(t, err)
		rec := request(http.MethodPost, "/api/v1/open-platform/accounts", appKey.Secret, body)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		require.Equal(t, "no-store", rec.Header().Get("Cache-Control"))
		var response struct {
			Data service.OpenPlatformAccountCreated
		}
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &response))
		created := response.Data
		require.NotNil(t, created.APIKey)
		rec = request(http.MethodGet, "/v1/models", created.APIKey.Secret, nil)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		rec = request(http.MethodGet, "/api/v1/open-platform/accounts", created.APIKey.Secret, nil)
		require.Equal(t, http.StatusUnauthorized, rec.Code)

		require.NotEmpty(t, created.APIKey.Secret)
		repeated, err := hub.CreateAccount(ctx, other.ID, input)
		require.NoError(t, err)
		require.Equal(t, created.ID, repeated.ID)
		require.Equal(t, created.APIKey.ID, repeated.APIKey.ID)
		require.Empty(t, repeated.APIKey.Secret)
		afterCount, err := client.User.Query().Count(ctx)
		require.NoError(t, err)
		require.Equal(t, userCount, afterCount)
		_, err = hub.Authenticate(ctx, created.APIKey.Secret, "inference")
		require.Error(t, err)
		_, _, err = hub.InferenceIdentity(ctx, appKey.Secret, external)
		require.Error(t, err)
		_, _, err = hub.InferenceIdentity(ctx, created.APIKey.Secret, "其他账号")
		require.Error(t, err)
		keys, err := hub.ListKeys(ctx, other.ID, 0)
		require.NoError(t, err)
		require.Len(t, keys, 2)
		require.Error(t, hub.RevokeKey(ctx, other.ID, created.APIKey.ID))
		require.Error(t, hub.RevokeAccountKey(ctx, app.ID, created.ID, created.APIKey.ID))
		_, err = hub.Account(ctx, app.ID, created.ID)
		require.Error(t, err)
		_, err = hub.UpdateAccountKeyGroup(ctx, other.ID, created.ID, created.APIKey.ID, public.ID)
		require.ErrorIs(t, err, service.ErrGroupNotAllowed)

		keyID, scope, err := hub.InferenceIdentity(ctx, created.APIKey.Secret, "")
		require.NoError(t, err)
		require.Equal(t, group.ID, scope.AccountGroupID)
		require.Equal(t, external, scope.ExternalUserID)
		accountWallet, err := hub.Wallet(ctx, other.ID, created.ID)
		require.NoError(t, err)
		require.Equal(t, accountWallet.ID, scope.WalletID)
		_, err = hub.Transfer(ctx, app.ID, created.ID, "allocate", "cross-external", "1")
		require.Error(t, err)
		_, err = hub.Transfer(ctx, other.ID, created.ID, "allocate", "external-balance", "30")
		require.Error(t, err)
		_, err = db.ExecContext(ctx, "UPDATE open_platform_wallets SET balance=50 WHERE app_id=$1 AND merchant_id IS NULL", other.ID)
		require.NoError(t, err)
		first, err := hub.Transfer(ctx, other.ID, created.ID, "allocate", "external-balance", "30")
		require.NoError(t, err)
		replay, err := hub.Transfer(ctx, other.ID, created.ID, "allocate", "external-balance", "30")
		require.NoError(t, err)
		require.Equal(t, first, replay)
		require.Equal(t, "20.00000000", first.Total.Balance)

		_, routed, e := hub.AccountInferenceIdentity(ctx, appKey.Secret, external, false)
		require.NoError(t, e)
		require.Equal(t, scope.WalletID, routed.WalletID)
		_, _, e = hub.AccountInferenceIdentity(ctx, appKey.Secret, "", false)
		require.Error(t, e)
		scope.ExternalRequestID = "distinctReference"
		appCtx := service.WithOpenPlatformBilling(ctx, scope)
		billing := repository.NewUsageBillingRepository(client, db)
		points := repository.NewUserRepository(client, db).(service.PointsRepository)
		rate, err := points.ReservePoints(appCtx, "third-party-hold", owner.ID, keyID, group.ID, 0.1)
		require.NoError(t, err)
		_, err = billing.Apply(appCtx, &service.UsageBillingCommand{
			RequestID: "external-usage", Model: "test", APIKeyID: keyID, UserID: owner.ID, BillingType: service.BillingTypePoints,
			PointsReservationID: "third-party-hold", PointsGroupID: group.ID, PointsPerUSD: rate, PointsCostUSD: 0.05,
		})
		require.NoError(t, err)
		accountWallet, err = hub.Wallet(ctx, other.ID, created.ID)
		require.NoError(t, err)
		require.Equal(t, "25.00000000", accountWallet.Available)
		ledger, err := hub.Usage(ctx, other.ID, 0, 0, external, "test", nil, nil, scope.WalletID)
		require.NoError(t, err)
		require.Len(t, ledger, 1)
		require.Equal(t, "merchant", ledger[0].WalletType)
		require.Equal(t, created.ID, *ledger[0].MerchantID)
		events, err := hub.Events(ctx, other.ID, 0)
		require.NoError(t, err)
		require.Len(t, events, 1)
		var event service.OpenPlatformUsage
		require.NoError(t, json.Unmarshal(events[0].Data, &event))
		require.True(t, ledger[0].CreatedAt.Equal(event.CreatedAt))
		event.CreatedAt = ledger[0].CreatedAt
		require.Equal(t, ledger[0], event)
		require.Contains(t, string(event.Metadata), "distinctReference")

		speechStore := billing.(service.SpeechStore)
		session := &service.SpeechSessionRecord{ID: "external-speech", RequestID: "external-speech", TicketHash: "external-ticket",
			APIKeyID: keyID, UserID: owner.ID, GroupID: group.ID, Model: speech.Model{Kind: "asr"},
			ExpiresAt: time.Now().Add(time.Minute), OpenPlatform: &scope}
		require.NoError(t, speechStore.CreateSpeechSession(ctx, session))
		_, err = speechStore.GetSpeechSession(appCtx, session.ID, keyID)
		require.NoError(t, err)
		_, err = hub.SetAccountEnabled(ctx, other.ID, created.ID, false)
		require.NoError(t, err)
		_, _, err = hub.InferenceIdentity(ctx, created.APIKey.Secret, "")
		require.Error(t, err)
		_, err = speechStore.GetSpeechSession(appCtx, session.ID, keyID)
		require.Error(t, err)
		_, err = hub.SetAccountEnabled(ctx, other.ID, created.ID, true)
		require.NoError(t, err)
		_, err = client.Group.UpdateOneID(group.ID).SetAllowPointsBilling(false).Save(ctx)
		require.NoError(t, err)
		_, _, err = hub.InferenceIdentity(ctx, created.APIKey.Secret, "")
		require.ErrorIs(t, err, service.ErrGroupNotAllowed)
		_, err = client.Group.UpdateOneID(group.ID).SetAllowPointsBilling(true).Save(ctx)
		require.NoError(t, err)
		require.NoError(t, hub.RevokeAccountKey(ctx, other.ID, created.ID, created.APIKey.ID))
		_, _, err = hub.InferenceIdentity(ctx, created.APIKey.Secret, "")
		require.Error(t, err)
		summary, err := hub.UsageSummary(ctx, other.ID, external, "", nil, nil, scope.WalletID)
		require.NoError(t, err)
		require.EqualValues(t, 1, summary.Requests)

		t.Run("原钱包关联、限额与轮换", func(t *testing.T) {
			person, e := client.User.Create().SetEmail(uuid.NewString() + "@example.com").SetExternalID("platform:wallet:test").SetPasswordHash("test").Save(ctx)
			require.NoError(t, e)
			_, e = db.ExecContext(ctx, `INSERT INTO ucenter_user_links(global_uid,account_id,account_no,external_id,user_id,link_id,status,operation_id,accepted_at)
            VALUES('7000000111',$1,'7000000111','platform:wallet:test',$2,$3,'active',$4,now())`, uuid.NewString(), person.ID, uuid.NewString(), uuid.NewString())
			require.NoError(t, e)
			family, e := hub.BeginUCSession(ctx, person.ID, uuid.NewString(), uuid.NewString())
			require.NoError(t, e)
			ticket, e := hub.StartWalletLink(ctx, other.ID, created.ID, external, true)
			require.NoError(t, e)
			_, e = hub.ConfirmWalletLink(ctx, person.ID, "local", ticket, "10", true)
			require.Error(t, e)
			_, e = hub.ConfirmWalletLink(ctx, person.ID, family, ticket, "0", true)
			require.Error(t, e)
			consent, e := hub.ConfirmWalletLink(ctx, person.ID, family, ticket, "10", true)
			require.NoError(t, e)
			_, e = hub.CompleteWalletLink(ctx, other.ID, created.ID, "wrong", consent.Code, true)
			require.Error(t, e)
			grant, e := hub.CompleteWalletLink(ctx, other.ID, created.ID, external, consent.Code, true)
			require.NoError(t, e)
			_, e = hub.CompleteWalletLink(ctx, other.ID, created.ID, external, consent.Code, true)
			require.Error(t, e)
			require.Equal(t, "7000000111", grant.AccountNo)
			original, e := hub.MemberWallet(ctx, other.ID, created.ID)
			require.NoError(t, e)
			require.Equal(t, grant.AccountNo, original.AccountNo)
			require.Equal(t, scope.WalletID, original.ID)
			require.WithinDuration(t, time.Now().Add(30*24*time.Hour), grant.Expires, 5*time.Second)
			rotated, e := hub.RotateWalletGrant(ctx, other.ID, grant.Refresh)
			require.NoError(t, e)
			_, e = hub.RotateWalletGrant(ctx, other.ID, grant.Refresh)
			require.Error(t, e)
			_, _, e = hub.WalletAccess(ctx, grant.Access, "inference")
			require.Error(t, e)
			_, auth, e := hub.WalletAccess(ctx, rotated.Access, "inference")
			require.NoError(t, e)
			require.Equal(t, scope.WalletID, auth.WalletID)
			_, _, e = hub.AccountInferenceIdentity(ctx, appKey.Secret, external, false)
			require.Error(t, e)
			for _, route := range []string{"/v1/chat/completions", "/v1/responses", "/v1/images/generations"} {
				router.POST(route, gin.HandlerFunc(gateway), func(c *gin.Context) {
					access, ok := service.OpenPlatformBillingFromContext(c.Request.Context())
					require.True(t, ok)
					require.Equal(t, auth.GrantID, access.GrantID)
					c.Status(http.StatusOK)
				})
				rec := request(http.MethodPost, route, rotated.Access, []byte(`{"stream":true}`))
				if route == "/v1/images/generations" {
					require.Equal(t, http.StatusForbidden, rec.Code)
				} else {
					require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
				}
			}
			for _, route := range []string{"/v1/models", "/api/v1/open-platform/my-usage", "/api/v1/open-platform/my-wallet"} {
				rec := request(http.MethodGet, route, rotated.Access, nil)
				require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
			}
			require.NotEqual(t, http.StatusOK, request(http.MethodGet, "/api/v1/open-platform/wallet", rotated.Access, nil).Code)
			delegated := service.WithOpenPlatformBilling(ctx, auth)
			rate, e := points.ReservePoints(delegated, "under-limit", owner.ID, keyID, group.ID, 0.1)
			require.NoError(t, e)
			_, e = points.ReservePoints(delegated, "over-limit", owner.ID, keyID, group.ID, 0.01)
			require.ErrorIs(t, e, service.ErrInsufficientPoints)
			_, e = billing.Apply(delegated, &service.UsageBillingCommand{RequestID: "delegated-use", Model: "test", APIKeyID: keyID, UserID: owner.ID, BillingType: service.BillingTypePoints, PointsReservationID: "under-limit", PointsGroupID: group.ID, PointsPerUSD: rate, PointsCostUSD: 0.1})
			require.NoError(t, e)
			_, e = points.ReservePoints(delegated, "limit-reached", owner.ID, keyID, group.ID, 0.01)
			require.ErrorIs(t, e, service.ErrInsufficientPoints)
			mine, e := hub.LinkedWallets(ctx, person.ID)
			require.NoError(t, e)
			require.Len(t, mine, 1)
			require.Equal(t, "10.00000000", mine[0].Spent)
			_, e = hub.LinkedLedger(ctx, outsider.ID, other.ID, 0)
			require.Error(t, e)
			require.NoError(t, hub.RevokeWalletGrant(ctx, person.ID, auth.GrantID))
			_, _, e = hub.AccountInferenceIdentity(ctx, appKey.Secret, external, false)
			require.Error(t, e)
			_, e = hub.RotateWalletGrant(ctx, other.ID, rotated.Refresh)
			require.Error(t, e)
			_, _, e = hub.WalletAccess(ctx, rotated.Access, "inference")
			require.Error(t, e)
		})
	})

	t.Run("待审应用仅本人可开通且重复操作不再签发", func(t *testing.T) {
		for _, status := range []string{"pending", "disabled", "rejected"} {
			var id int64
			require.NoError(t, db.QueryRowContext(ctx, "INSERT INTO open_platform_applications(owner_id,name,mode,status) VALUES($1,$2,'shared',$3) RETURNING id", outsider.ID, "历史应用"+status, status).Scan(&id))
			require.Error(t, hub.ActivateApplication(ctx, owner.ID, id))
			if status != "pending" {
				require.Error(t, hub.ActivateApplication(ctx, outsider.ID, id))
				continue
			}
			for i := 0; i < 2; i++ {
				require.NoError(t, hub.ActivateApplication(ctx, outsider.ID, id))
			}
			keys, e := hub.ListKeys(ctx, id, 0)
			require.NoError(t, e)
			require.Len(t, keys, 1)
			a, e := hub.Application(ctx, id, outsider.ID)
			require.NoError(t, e)
			require.Equal(t, "active", a.Status)
			require.Nil(t, a.InferenceGroupID)
			require.NotEmpty(t, a.MaskedKey)
			secret, e := hub.RevealApplicationKey(ctx, outsider.ID, id, keys[0].ID)
			require.NoError(t, e)
			_, _, e = hub.InferenceIdentity(ctx, secret, "")
			require.Error(t, e)
			require.NoError(t, hub.RevokeKey(ctx, id, keys[0].ID))
			_, e = hub.RevealApplicationKey(ctx, outsider.ID, id, keys[0].ID)
			require.Error(t, e)
		}
	})
	t.Run("自助开通及密钥撤销", func(t *testing.T) {
		in := service.OpenPlatformApplicationInput{OwnerID: owner.ID, Name: "自助应用", Mode: "shared", CreationID: "one"}
		pending, err := hub.CreateApplication(ctx, in, false)
		require.NoError(t, err)
		require.Equal(t, "active", pending.Status)
		duplicate, e := hub.CreateApplication(ctx, in, false)
		require.NoError(t, e)
		require.Equal(t, pending.ID, duplicate.ID)
		list, e := hub.ListKeys(ctx, pending.ID, 0)
		require.NoError(t, e)
		require.Len(t, list, 1)
		require.Len(t, list[0].Scopes, 7)
		secret, e := hub.RevealApplicationKey(ctx, owner.ID, pending.ID, list[0].ID)
		require.NoError(t, e)
		_, e = hub.RevealApplicationKey(ctx, outsider.ID, pending.ID, list[0].ID)
		require.Error(t, e)
		_, e = hub.EditApplication(ctx, owner.ID, pending.ID, service.ApplicationEdit{Permissions: []string{"app:read"}, Version: 1})
		require.NoError(t, e)
		_, e = hub.Authenticate(ctx, secret, "inference")
		require.Error(t, e)
		_, e = hub.EditApplication(ctx, owner.ID, pending.ID, service.ApplicationEdit{Permissions: []string{}, Version: 1})
		require.Error(t, e)
		key, err := hub.IssueKey(ctx, pending.ID, "key", []string{"app:read"})
		require.NoError(t, err)
		got, err := hub.Authenticate(ctx, key.Secret, "app:read")
		require.NoError(t, err)
		require.Equal(t, pending.ID, got.ID)
		_, err = hub.Authenticate(ctx, key.Secret, "points:transfer")
		require.Error(t, err)
		require.NoError(t, hub.RevokeKey(ctx, pending.ID, key.ID))
		_, err = hub.Authenticate(ctx, key.Secret, "app:read")
		require.Error(t, err)
	})
	t.Run("本人积分结算与店铺请求关联", func(t *testing.T) {
		a, e := hub.CreateApplication(ctx, service.OpenPlatformApplicationInput{OwnerID: owner.ID, Name: "代付核对"}, false)
		require.NoError(t, e)
		group, e := client.Group.Create().SetName("店铺代付积分组").SetIsExclusive(true).SetPlatform("openai").SetAllowPointsBilling(true).SetPointsPerUsd(100).Save(ctx)
		require.NoError(t, e)
		_, e = db.ExecContext(ctx, "UPDATE users SET points_balance=100,points_reserved=0 WHERE id=$1", owner.ID)
		require.NoError(t, e)
		prior, e := hub.AccountPoints(ctx, owner.ID, a.ID, 0, 0)
		require.NoError(t, e)
		ref := strings.Repeat("a", 32)
		appCtx := service.WithOpenPlatformBilling(ctx, service.OpenPlatformBillingScope{OwnerBilling: true, Smart: true, AppID: a.ID, OwnerID: owner.ID, ExternalRequestID: ref})
		repo := repository.NewUserRepository(client, db).(service.PointsRepository)
		rate, e := repo.ReservePoints(appCtx, "shop-personal", owner.ID, *a.InferenceKeyID, group.ID, 0.2)
		require.NoError(t, e)
		cmd := &service.UsageBillingCommand{RequestID: "shop-usage", BillingType: service.BillingTypePoints, APIKeyID: *a.InferenceKeyID, UserID: owner.ID, Model: "test", PointsReservationID: "shop-personal", PointsGroupID: group.ID, PointsPerUSD: rate, PointsCostUSD: 0.05}
		_, e = repository.NewUsageBillingRepository(client, db).Apply(appCtx, cmd)
		require.NoError(t, e)
		report, e := hub.AccountPoints(ctx, owner.ID, a.ID, 0, 0)
		require.NoError(t, e)
		require.NotEmpty(t, report.Usage)
		require.Equal(t, ref, report.Usage[0].Reference)
		require.Equal(t, "5.00000000", report.Usage[0].Points)
		require.NotEqual(t, prior.Spent, report.Spent)
		require.Equal(t, "95.00000000", report.Available)
		other, e := hub.AccountPoints(ctx, owner.ID, app.ID, 0, 0)
		require.NoError(t, e)
		require.Empty(t, other.Usage[0].Reference)
	})

}
