// 版权所有 (c) 2027 成都众联思索科技有限公司，保留所有权利。
package handler

import (
	"strings"
	"testing"
)

func TestStationMemberProof(t *testing.T) {
	i := stationInput{External: "workmesh:test:personal:workmesh:user:23", UID: "121", Number: "1234567890", Request: strings.Repeat("a", 43)}
	m := stationMember{ucMember: ucMember{UID: i.UID, Number: i.Number, Account: "36ae2e87-9c20-4e2c-a8b7-526b213aee09", Status: "not_linked"}, Request: i.Request, Source: "23"}
	if !i.matches(m) {
		t.Fatal("首次关联被拒绝")
	}
	m.Status = "linked"
	m.External = "61"
	if i.matches(m) {
		t.Fatal("缺少关联回执")
	}
	m.Link = "f981c47d-46ac-4a14-97d5-63f8ee91f913"
	if !i.matches(m) {
		t.Fatal("无法复用现行回执")
	}
	for _, mutate := range []func(*stationMember){func(v *stationMember) { v.UID = "22" }, func(v *stationMember) { v.Source = "3" }, func(v *stationMember) { v.Request = "other" }, func(v *stationMember) { v.Number = "1234567891" }} {
		n := m
		mutate(&n)
		if i.matches(n) {
			t.Fatal("接受了错误的关联身份")
		}
	}
}
