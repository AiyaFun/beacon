package api

import (
	"strings"
	"testing"
	"time"

	"iyunci.cn/beacon/internal/store"
)

// 归一表逐个钉死（轮12 组4）：写错不报错只漏条，所以每态都要有用例。
func TestRunStatusNormalization(t *testing.T) {
	agent := map[string]string{"awaiting_confirm": "waiting", "waiting_browser": "waiting", "waiting_quota": "running", "queued": "running", "running": "running", "done": "done", "failed": "failed", "cancelled": "cancelled", "weird": "running"}
	for in, want := range agent {
		if got := agentRunStatus(in); got != want {
			t.Fatalf("agent %s -> %s want %s", in, got, want)
		}
	}
	pub := map[string]string{"published": "done", "failed": "failed", "skipped": "cancelled", "ready": "waiting", "filled": "waiting", "submitted": "waiting", "pending": "waiting"}
	for in, want := range pub {
		if got := publishRunStatus(in); got != want {
			t.Fatalf("publish %s -> %s want %s", in, got, want)
		}
	}
	bro := map[string]string{"done": "done", "failed": "failed", "expired": "cancelled", "cancelled": "cancelled", "claimed": "running", "pending": "waiting"}
	for in, want := range bro {
		if got := browserRunStatus(in); got != want {
			t.Fatalf("browser %s -> %s want %s", in, got, want)
		}
	}
	if got := workflowRunStatus("paused"); got != "running" {
		t.Fatalf("workflow 未知态应 running 得 %s", got)
	}
	if d := agentRunDetail("waiting_quota", 3, strp("长配额文案")); !strings.Contains(d, "北京时间 0 点") || strings.Contains(d, "长配额文案") {
		t.Fatalf("quota detail 不应摆 error: %s", d)
	}
	if d := agentRunDetail("queued", 0, nil); !strings.Contains(d, "在排队") {
		t.Fatalf("queued detail: %s", d)
	}
	if d := collectRunDetail(10, 4, 6, nil); d != "收到 10 条（新增 4 · 更新 6）" {
		t.Fatalf("collect detail: %s", d)
	}
}

func strp(s string) *string { return &s }

// 合并冒烟：五类各一条，waiting 的发布任务应排在 agent running 前，采集计入 done。
func TestHomeMergedRunsSynthetic(t *testing.T) {
	a, mem := testApp(t)
	h := webSession(mem, "owner")
	now := time.Now()
	if mem.AgentRuns == nil {
		mem.AgentRuns = map[string]store.AgentRunRecord{}
	}
	mem.AgentRuns["ag1"] = store.AgentRunRecord{ID: "ag1", WorkspaceID: "ws1", MemberID: "m1", Goal: "在跑的活", Status: "running", Steps: 2, UpdatedAt: now}
	if mem.WorkflowRuns == nil {
		mem.WorkflowRuns = map[string]store.WorkflowRunRow{}
	}
	mem.WorkflowRuns["wf1"] = store.WorkflowRunRow{ID: "wf1", WorkspaceID: "ws1", Status: "failed", StepIndex: 1, UpdatedAt: now}
	mem.CollectionRuns = append(mem.CollectionRuns, store.CollectionRunRow{WorkspaceID: "ws1", Scope: "rival", Platform: "douyin", TargetName: "对手", RanAt: now, Items: 5, Created: 5})
	mem.PublishPlans = append(mem.PublishPlans, store.PublishPlanFull{ID: "pl1", Status: "open", CreatedAt: now, Tasks: []store.PublishTaskFull{{ID: "pt1", Platform: "douyin", Status: "ready", Title: "待发稿"}}})

	r := do(a, "GET", "/api/app/home/overview", h, "")
	body := r.Body.String()
	if r.Code != 200 || !strings.Contains(body, `"runsCounts"`) {
		t.Fatalf("overview: %d %s", r.Code, body[:min(400, len(body))])
	}
	// activeRuns 里发布 waiting 应在 agent running 之前
	ai := strings.Index(body, `"activeRuns"`)
	seg := body[ai:]
	pubI, agI := strings.Index(seg, "待发稿"), strings.Index(seg, "在跑的活")
	if pubI < 0 || agI < 0 || pubI > agI {
		t.Fatalf("waiting 应优先: pub=%d ag=%d seg=%s", pubI, agI, seg[:min(600, len(seg))])
	}
	if !strings.Contains(body, `"waiting":1`) || !strings.Contains(body, `"done":1`) {
		t.Fatalf("计数应含 waiting/done: %s", body)
	}
}
