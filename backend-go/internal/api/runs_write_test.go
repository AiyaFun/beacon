package api

import (
	"strings"
	"testing"

	"iyunci.cn/beacon/internal/store"
)

func TestRunsSessionWriteSynthetic(t *testing.T) {
	a, mem := testApp(t)
	owner := webSession(mem, "owner")
	pending := `{"id":"call1","name":"create_draft","arguments":"{}"}`
	if mem.AgentRuns == nil {
		mem.AgentRuns = map[string]store.AgentRunRecord{}
	}
	mem.AgentRuns["r-wait"] = store.AgentRunRecord{ID: "r-wait", WorkspaceID: "ws1", MemberID: "m1", Goal: "等确认的活", Status: "awaiting_confirm", Pending: &pending, Messages: `[]`}
	mem.AgentRuns["r-live"] = store.AgentRunRecord{ID: "r-live", WorkspaceID: "ws1", MemberID: "m1", Goal: "在跑的活", Status: "running"}
	mem.AgentRuns["r-other-ws"] = store.AgentRunRecord{ID: "r-other-ws", WorkspaceID: "wsX", MemberID: "m1", Goal: "别人工作区", Status: "running"}

	// 越权：同事（同工作区另一成员）确认 → 被拒（只有发起人能确认）
	mem.Sessions["tok2"] = store.Session{MemberID: "m2", TenantID: "t1", WorkspaceID: "ws1", AccountID: "acc1", Role: "owner", MemberName: "同事"}
	colleague := map[string]string{"Cookie": "beacon_session=tok2"}
	rec := do(a, "POST", "/api/app/runs/decide", colleague, `{"runId":"r-wait","approve":false}`)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"ok":false`) || !strings.Contains(rec.Body.String(), "只有发起") {
		t.Fatalf("同事确认应被拒: %d %s", rec.Code, rec.Body.String())
	}
	if mem.AgentRuns["r-wait"].Status != "awaiting_confirm" {
		t.Fatalf("被拒后状态不应变: %s", mem.AgentRuns["r-wait"].Status)
	}
	// 同事追问也被拒
	rec = do(a, "POST", "/api/app/runs/note", colleague, `{"runId":"r-wait","text":"帮看下"}`)
	if !strings.Contains(rec.Body.String(), "只有发起") {
		t.Fatalf("同事追问应被拒: %s", rec.Body.String())
	}
	// 本人拒绝 → 回到 running（pending 被抢占清空，补 rejected 流水）
	rec = do(a, "POST", "/api/app/runs/decide", owner, `{"runId":"r-wait","approve":false}`)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"ok":true`) {
		t.Fatalf("本人拒绝失败: %d %s", rec.Code, rec.Body.String())
	}
	if got := mem.AgentRuns["r-wait"]; got.Status != "running" || got.Pending != nil {
		t.Fatalf("拒绝后应 running 且 pending 清空: %+v", got)
	}
	// 本人追问（活着的状态记未送达追问）
	rec = do(a, "POST", "/api/app/runs/note", owner, `{"runId":"r-live","text":"标题再口语一点"}`)
	if !strings.Contains(rec.Body.String(), `"ok":true`) {
		t.Fatalf("本人追问失败: %s", rec.Body.String())
	}
	// 空追问被拒
	rec = do(a, "POST", "/api/app/runs/note", owner, `{"runId":"r-live","text":"  "}`)
	if !strings.Contains(rec.Body.String(), `"ok":false`) {
		t.Fatalf("空追问应被拒: %s", rec.Body.String())
	}
	// 取消本人运行 → cancelled
	rec = do(a, "POST", "/api/app/runs/cancel", owner, `{"runId":"r-live"}`)
	if !strings.Contains(rec.Body.String(), `"ok":true`) || mem.AgentRuns["r-live"].Status != "cancelled" {
		t.Fatalf("取消失败: %s status=%s", rec.Body.String(), mem.AgentRuns["r-live"].Status)
	}
	// 跨工作区取消 → 不存在（不泄露）
	rec = do(a, "POST", "/api/app/runs/cancel", owner, `{"runId":"r-other-ws"}`)
	if !strings.Contains(rec.Body.String(), `"ok":false`) || mem.AgentRuns["r-other-ws"].Status != "running" {
		t.Fatalf("跨工作区应拒且不变: %s", rec.Body.String())
	}
	// 只读角色（viewer）三动作全 403
	mem.Sessions["tok3"] = store.Session{MemberID: "m3", TenantID: "t1", WorkspaceID: "ws1", AccountID: "acc1", Role: "viewer", MemberName: "访客"}
	viewer := map[string]string{"Cookie": "beacon_session=tok3"}
	if rec = do(a, "POST", "/api/app/runs/cancel", viewer, `{"runId":"r-wait"}`); rec.Code != 403 {
		t.Fatalf("viewer 应 403: %d", rec.Code)
	}
}
