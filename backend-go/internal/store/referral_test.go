package store

import (
	"context"
	"testing"
	"time"
)

func TestApplyReferralSynthetic(t *testing.T) {
	m := &Memory{}
	now := time.Now()
	exp := now.Add(10 * 24 * time.Hour)
	m.TenantPlanSeed = map[string]struct {
		Plan      string
		ExpiresAt *time.Time
	}{
		"inviter": {Plan: "trial", ExpiresAt: &exp},
		"invitee": {Plan: "trial", ExpiresAt: &exp},
	}
	m.ReferralCodes = map[string]string{"inviter": "ABCD2345"}
	m.Workspaces = map[string]Workspace{"wsI": {ID: "wsI", TenantID: "inviter", Name: "主工作区"}}
	res, err := m.ApplyReferral(context.Background(), "invitee", " abcd2345 ", now)
	if err != nil || !res.OK || res.InviteeDays != 7 || res.InviterDays != 7 {
		t.Fatalf("归因结果: %+v err=%v", res, err)
	}
	if m.ReferredBy["invitee"] != "inviter" || len(m.ReferralGrants) != 1 {
		t.Fatalf("落账: referredBy=%v grants=%v", m.ReferredBy, m.ReferralGrants)
	}
	if got := m.TenantPlanSeed["inviter"].ExpiresAt; got == nil || got.Sub(exp) != 7*24*time.Hour {
		t.Fatalf("邀请方顺延 7 天: %v", got)
	}
	if len(m.Notifications) != 1 {
		t.Fatalf("邀请方通知: %d", len(m.Notifications))
	}
	// 重复归因被唯一键挡下
	res2, _ := m.ApplyReferral(context.Background(), "invitee", "ABCD2345", now)
	if res2.OK {
		t.Fatal("同租户重复领奖应被挡")
	}
	// 自邀 / 坏形状 / 不存在：一律 ok:false 且不落账
	for _, c := range []struct{ invitee, code string }{
		{"inviter", "ABCD2345"}, {"other", "ZZZZ9999"}, {"other", "bad!code"},
	} {
		r, _ := m.ApplyReferral(context.Background(), c.invitee, c.code, now)
		if r.OK {
			t.Fatalf("应拒绝: %+v", c)
		}
	}
	if len(m.ReferralGrants) != 1 {
		t.Fatal("拒绝路径不应新增落账")
	}
	// 无归因（不调用）时计划不变已由上断言覆盖；extendPlan 边界：free 给新 trial、enterprise 跳过
	if _, _, gave := extendPlanGo("enterprise", nil, 7, now); gave {
		t.Fatal("enterprise 应跳过")
	}
	if p, _, gave := extendPlanGo("free", nil, 7, now); !gave || p != "trial" {
		t.Fatal("free 应给 trial")
	}
}
