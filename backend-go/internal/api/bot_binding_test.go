package api

import (
	"context"
	"testing"

	"iyunci.cn/beacon/internal/bot"
	"iyunci.cn/beacon/internal/store"
)

func TestBotDispatchBindingFromStore(t *testing.T) {
	app, mem := testApp(t)
	oa := "feishu:ou_123"
	mem.Members = []store.MemberRecord{{ID: "m9", TenantID: "t1", Name: "绑定者", Role: "editor", Status: "active", OaIdentity: &oa}}
	d := botDispatcher{a: app, integ: &bot.Integration{Provider: "feishu"}}
	m, deny := d.resolve(context.Background(), bot.DispatchRequest{WorkspaceID: "ws1", SenderID: "ou_123"})
	if deny != "" || m == nil || m.MemberID != "m9" {
		t.Fatalf("绑定查询应命中: m=%+v deny=%q", m, deny)
	}
	// 未绑定如实回绑定话术
	m, deny = d.resolve(context.Background(), bot.DispatchRequest{WorkspaceID: "ws1", SenderID: "ou_unknown"})
	if m != nil || deny == "" {
		t.Fatalf("未绑定应回话术: m=%+v deny=%q", m, deny)
	}
}
