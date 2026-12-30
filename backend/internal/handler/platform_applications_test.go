//go:build unit

// 版权所有 (c) 2026 WorkMesh。保留所有权利。
package handler

import (
	"context"
	"errors"
	"net"
	"testing"
)

func TestPlatformDelegatedApplications(t *testing.T) {
	for _, tc := range []struct {
		scope       string
		read, write bool
	}{
		{"openid profile", false, false}, {"sub2api:applications:read", true, false}, {"sub2api:applications:write", false, true}, {"sub2api:applications:read sub2api:applications:write", true, true},
	} {
		g := delegatedGrant{Client: "client", External: "workmesh:test:personal:workmesh:user:7", Audience: "sub2api", Scope: tc.scope}
		if g.allows("GET") != tc.read || g.allows("PATCH") != tc.write || g.allows("POST") != tc.write || g.allows("DELETE") {
			t.Fatalf("授权范围错误 %s", tc.scope)
		}
		g.Client = ""
		if g.allows("POST") || g.allows("GET") {
			t.Fatal("未指定客户端时不允许访问")
		}
	}
}

func TestPlatformDialBoundaries(t *testing.T) {
	for _, tt := range []struct {
		name    string
		first   error
		success int
		cancel  bool
		want    int
	}{
		{"短暂超时", context.DeadlineExceeded, 3, false, 3},
		{"持续超时", context.DeadlineExceeded, 0, false, 5},
		{"拒绝连接", errors.New("拒绝连接"), 0, false, 1},
		{"取消拨号", context.DeadlineExceeded, 0, true, 1},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			n := 0
			_, err := dialPlatformWith(ctx, "tcp", "platform.zoomtk.com:443", func(ctx context.Context, network, address string) (net.Conn, error) {
				n++
				if tt.cancel {
					cancel()
				}
				if n == tt.success {
					return nil, nil
				}
				return nil, tt.first
			})
			if n != tt.want || (err == nil) != (tt.success > 0) || tt.cancel && !errors.Is(err, context.Canceled) {
				t.Fatalf("拨号次数 %d，错误 %v", n, err)
			}
		})
	}
}
