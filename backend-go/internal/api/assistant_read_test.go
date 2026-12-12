package api

import (
	"strings"
	"testing"
	"time"

	"iyunci.cn/beacon/internal/store"
)

func TestAssistantOverviewSynthetic(t *testing.T) {
	a, mem := testApp(t)
	h := webSession(mem, "owner")
	now := time.Now()
	pending := `{"tool":"create_draft","args":{}}`
	mem.AgentRuns = map[string]store.AgentRunRecord{
		"run1": {ID: "run1", WorkspaceID: "ws1", AccountID: "acc1", MemberID: "m1", Goal: "写口播", Status: "awaiting_confirm", Pending: &pending, CreatedAt: now, UpdatedAt: now},
		"run2": {ID: "run2", WorkspaceID: "ws1", AccountID: "acc1", MemberID: "other", Goal: "别人的", Status: "awaiting_confirm", CreatedAt: now, UpdatedAt: now},
	}
	mem.AgentSteps = map[string][]store.AgentStepRecord{
		"run1": {{Seq: 1, RunID: "run1", Kind: "tool_call", Tool: "search_library", OK: true}},
	}
	// 工作区关掉一个工具：应从清单消失（两道拦截的第一道）
	mem.Workspaces = map[string]store.Workspace{"ws1": {ID: "ws1", AgentToolConfig: `{"search_library": false}`}}
	rec := do(a, "GET", "/api/app/assistant/overview?run=run1", h, "")
	if rec.Code != 200 {
		t.Fatalf("assistant: %d %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	for _, want := range []string{`"goal":"写口播"`, `"status":"awaiting_confirm"`, `"tool":"search_library"`, `"id":"run1"`} {
		if !strings.Contains(body, want) {
			t.Fatalf("assistant 缺 %s: %s", want, body)
		}
	}
	// waiting 只算本人（run2 是别人的，不应被当作 waiting 顶出来）——detail 是 run1 本人，waiting.id 应为 run1
	if !strings.Contains(body, `"waiting":{"goal":"写口播","id":"run1"}`) && !strings.Contains(body, `"waiting":{"id":"run1"`) {
		t.Fatalf("waiting 口径不对: %s", body)
	}
	if strings.Contains(body, `"waiting":{"goal":"别人的"`) {
		t.Fatalf("别人的运行被当成 waiting: %s", body)
	}
	// 工具清单非空（注册表 53 个按角色过滤后应有若干）
	if !strings.Contains(body, `"tools":[`) || strings.Contains(body, `"tools":[]`) {
		t.Fatalf("工具清单为空: %s", body)
	}
	rec = do(a, "GET", "/app-spa/assistant", nil, "")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "chat/stream") {
		t.Fatalf("spa assistant: %d", rec.Code)
	}
}
