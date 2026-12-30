//go:build unit

// 版权所有 (c) 2026 WorkMesh。保留所有权利。
package handler

import "testing"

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
