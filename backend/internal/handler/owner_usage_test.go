// 版权所有 (c) 2027 WorkMesh。保留所有权利。
package handler

import (
	"context"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"testing"
)

func TestOwnerUsageRecordContext(t *testing.T) {
	r := service.OpenPlatformBillingScope{AppID: 10, OwnerID: 12, OwnerBilling: true, Smart: true, ExternalRequestID: "test"}
	parent := service.WithOpenPlatformBilling(context.Background(), r)
	ctx := usageRecordContext(parent, nil)
	if got, ok := service.OpenPlatformRouteFromContext(ctx); !ok || got.ExternalRequestID != "test" || !got.OwnerBilling {
		t.Fatal("异步计费缺少个人路由")
	}
	if _, ok := service.OpenPlatformBillingFromContext(ctx); ok {
		t.Fatal("个人路由不得进入钱包扣款")
	}
}
