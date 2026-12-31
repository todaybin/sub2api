// 版权所有 (c) 2026 WorkMesh。保留所有权利。
package handler

import "testing"

func TestDelegatedAccountIsolation(t *testing.T) {
	g := delegatedGrant{Client: "opc", Audience: "sub2api", External: "workmesh:test:personal:workmesh:user:42", Scope: "openid profile sub2api:account:read"}
	if !g.allowsAccount() || g.allows("GET") || g.allows("POST") {
		t.Fatal("账号服务不能管理应用")
	}
	for _, s := range []string{"openid profile", "openid profile sub2api:applications:read", g.Scope + " sub2api:applications:write"} {
		g.Scope = s
		if g.allowsAccount() {
			t.Fatal("账号服务必须单独授权")
		}
	}
}
