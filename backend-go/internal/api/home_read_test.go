package api

import (
	"strings"
	"testing"
	"time"

	"iyunci.cn/beacon/internal/store"
)

func TestHomeOverviewSynthetic(t *testing.T) {
	a, mem := testApp(t)
	h := webSession(mem, "owner")
	now := time.Now()
	exp := now.Add(10 * 24 * time.Hour)
	mem.TenantPlanSeed = map[string]struct {
		Plan      string
		ExpiresAt *time.Time
	}{"t1": {Plan: "trial", ExpiresAt: &exp}}
	mem.TasksSeed = []struct {
		WorkspaceID string
		Row         store.TaskRow
	}{
		{WorkspaceID: "ws1", Row: store.TaskRow{ID: "tk1", Title: "回访客户", CreatedAt: now}},
		{WorkspaceID: "ws1", Row: store.TaskRow{ID: "tk2", Title: "已做完的", Done: true, CreatedAt: now}},
	}
	mem.ProvidersSeed = []struct {
		TenantID string
		Row      store.TenantProviderRow
	}{
		{TenantID: "t1", Row: store.TenantProviderRow{ID: "pv1", Vendor: "deepseek", Model: "deepseek-chat", IsDefault: true}},
		{TenantID: "t1", Row: store.TenantProviderRow{ID: "pv2", Vendor: "bad", Status: "failed"}},
	}
	if mem.AgentRuns == nil {
		mem.AgentRuns = map[string]store.AgentRunRecord{}
	}
	mem.AgentRuns["run1"] = store.AgentRunRecord{ID: "run1", WorkspaceID: "ws1", MemberID: "m1", Goal: "正在写的稿", Status: "running"}
	mem.AgentRuns["run2"] = store.AgentRunRecord{ID: "run2", WorkspaceID: "ws1", MemberID: "m1", Goal: "已完结", Status: "done"}
	rec := do(a, "GET", "/api/app/home/overview", h, "")
	if rec.Code != 200 {
		t.Fatalf("home: %d %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	for _, want := range []string{"正在写的稿", "回访客户", `"taskOpenCount":1`, `"isTrial":true`, `"remaining":10`, "deepseek-chat", `"personaBlank":true`, "AI 执行"} {
		if !strings.Contains(body, want) {
			t.Fatalf("home 缺 %s: %s", want, body)
		}
	}
	if strings.Contains(body, "已完结") || strings.Contains(body, `"id":"pv2"`) {
		t.Fatalf("不该出现的条目混入: %s", body)
	}
	// 试用纯函数：过期与非 trial 都不算试用中
	if got := trialProgress("pro", nil, now)["isTrial"]; got != false {
		t.Fatalf("pro 不应试用中")
	}
	past := now.Add(-time.Hour)
	if got := trialProgress("trial", &past, now)["isTrial"]; got != false {
		t.Fatalf("过期不应试用中")
	}
	if rec = do(a, "GET", "/app-spa/home", nil, ""); rec.Code != 200 {
		t.Fatalf("spa home: %d", rec.Code)
	}
}
