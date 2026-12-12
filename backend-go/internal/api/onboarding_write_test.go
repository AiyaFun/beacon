package api

import (
	"strings"
	"testing"
	"time"

	"iyunci.cn/beacon/internal/store"
)

func TestOnboardingWizardSynthetic(t *testing.T) {
	a, mem := testApp(t)
	h := webSession(mem, "owner")
	now := time.Now()
	mem.AgentData = &store.AgentDataState{StudioAccounts: map[string]store.StudioAccountRow{"acc1": {ID: "acc1", PersonaCard: "{}"}}}
	mem.Accounts["ws1"] = []store.Account{{ID: "acc1", Name: "我的账号", Platform: "multi", Status: "active"}}
	mem.BattlePosts = []store.BattlePostRow{
		{ID: "bp1", CompetitorID: "cp1", Platform: "xiaohongshu", Title: "家常菜做法大全", PublishedAt: &now},
		{ID: "bp2", CompetitorID: "cp1", Platform: "xiaohongshu", Title: "家常菜第二弹", PublishedAt: &now},
	}
	mem.Competitors["ws1"] = []store.Competitor{{ID: "cp1", Platform: "xiaohongshu", Handle: "cook01", Name: "做菜的"}}

	// URL 解析单元（对 TS 口径抽查）
	for raw, want := range map[string]string{
		"https://www.douyin.com/user/MS4wLjABAAAA": "douyin/MS4wLjABAAAA",
		"space.bilibili.com/12345":                 "bilibili/12345",
		"https://x.com/someone":                    "x/someone",
		"https://x.com/home":                       "",
		"https://www.tiktok.com/@chef.zhang":       "tiktok/chef.zhang",
		"https://v.douyin.com/abc/":                "",
		"weibo.com/u/1234567":                      "weibo/1234567",
	} {
		p, hd, ok := parseCompetitorURL(raw)
		got := ""
		if ok {
			got = p + "/" + hd
		}
		if got != want {
			t.Fatalf("parse %s: got %q want %q", raw, got, want)
		}
	}
	// ① profile：赛道清洗 + 保存 + 主页认领（占位行升级）
	rec := do(a, "POST", "/api/app/onboarding/profile", h, `{"niche":"家常菜!!","platforms":["xiaohongshu","bogus"],"sentence":"我教做菜","profileUrl":"https://www.xiaohongshu.com/user/profile/u123"}`)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"ok":true`) {
		t.Fatalf("profile: %d %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "已记下你的账号") {
		t.Fatalf("认领回执: %s", rec.Body.String())
	}
	acc := mem.Accounts["ws1"][0]
	if acc.Platform != "xiaohongshu" || acc.Handle != "u123" || acc.Name == "我的账号" {
		t.Fatalf("占位行应升级: %+v", acc)
	}
	// 赛道太短被拒
	rec = do(a, "POST", "/api/app/onboarding/profile", h, `{"niche":"菜","platforms":["xiaohongshu"]}`)
	if !strings.Contains(rec.Body.String(), "赛道词要 2 到 20 个字") {
		t.Fatalf("短赛道应拒: %s", rec.Body.String())
	}
	// 没选平台被拒
	rec = do(a, "POST", "/api/app/onboarding/profile", h, `{"niche":"家常菜","platforms":[]}`)
	if !strings.Contains(rec.Body.String(), "至少选一个主战平台") {
		t.Fatalf("无平台应拒: %s", rec.Body.String())
	}
	// ② suggest：库内提到赛道的同行，未订阅才建议
	rec = do(a, "POST", "/api/app/onboarding/suggest", h, `{"niche":"家常菜"}`)
	if !strings.Contains(rec.Body.String(), "做菜的") || !strings.Contains(rec.Body.String(), `"posts":2`) {
		t.Fatalf("suggest: %s", rec.Body.String())
	}
	// ③ competitors：链接建档订阅 + 选中订阅；认不出的如实失败
	rec = do(a, "POST", "/api/app/onboarding/competitors", h, `{"urls":["https://www.douyin.com/user/sec999","https://example.com/nope"],"competitorIds":["cp1"]}`)
	body := rec.Body.String()
	if !strings.Contains(body, `"subscribed":2`) || !strings.Contains(body, "没认出是哪个平台") {
		t.Fatalf("competitors: %s", body)
	}
	// 订完再建议 → 已订阅的不再出现
	rec = do(a, "POST", "/api/app/onboarding/suggest", h, `{"niche":"家常菜"}`)
	if strings.Contains(rec.Body.String(), "做菜的") {
		t.Fatalf("已订阅不应再建议: %s", rec.Body.String())
	}
	// ④ generate：流水线闸如实拒（不直触发真采集）
	rec = do(a, "POST", "/api/app/onboarding/generate", h, `{}`)
	if !strings.Contains(rec.Body.String(), `"ok":false`) || !strings.Contains(rec.Body.String(), "worker") {
		t.Fatalf("generate 闸: %s", rec.Body.String())
	}
	// ⑤ readiness：八源结构 + 已订阅点亮竞对源
	rec = do(a, "POST", "/api/app/onboarding/readiness", h, `{}`)
	body = rec.Body.String()
	if !strings.Contains(body, `"total":8`) || !strings.Contains(body, "来自竞对") {
		t.Fatalf("readiness: %s", body)
	}
	// viewer 调 profile 403（persona.edit）
	mem.Sessions["tok3"] = store.Session{MemberID: "m3", TenantID: "t1", WorkspaceID: "ws1", AccountID: "acc1", Role: "viewer", MemberName: "访客"}
	viewer := map[string]string{"Cookie": "beacon_session=tok3"}
	if rec = do(a, "POST", "/api/app/onboarding/profile", viewer, `{"niche":"家常菜","platforms":["xiaohongshu"]}`); rec.Code != 403 {
		t.Fatalf("viewer 应 403: %d", rec.Code)
	}
	// 就绪度纯函数：空事实 → 竞对/灵感沉默、赛道有则日历常青亮
	f := &store.ReadinessFacts{PostsByPlatform: map[string]int{}}
	srcs, active, cold := computeReadiness(personaCard{Niche: "家常菜", Platforms: []string{"xiaohongshu"}}, f, now)
	if active != 2 || !cold || len(srcs) != 8 {
		t.Fatalf("readiness 纯函数: active=%d cold=%v n=%d", active, cold, len(srcs))
	}
}
