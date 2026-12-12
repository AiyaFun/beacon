package api

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"iyunci.cn/beacon/internal/llm"
	"iyunci.cn/beacon/internal/store"
)

// 合成验证（轮12 组3）：assistant 派活发起→运行→确认全链（假执行体，不触发外部渠道）。
func TestAssistantStartChainSynthetic(t *testing.T) {
	a, mem := testApp(t)
	h := webSession(mem, "owner")

	// 无渠道：501 如实不假装开始
	r0 := do(a, "POST", "/api/app/assistant/start", h, `{"goal":"帮我看看选题"}`)
	if r0.Code != 501 {
		t.Fatalf("无渠道应 501: %d %s", r0.Code, r0.Body.String())
	}
	// provider 不存在 → 归属校验拒
	r1 := do(a, "POST", "/api/app/assistant/start", h, `{"goal":"做事","modelId":"nope-provider"}`)
	if strings.Contains(r1.Body.String(), `"ok":true`) || !strings.Contains(r1.Body.String(), "渠道") {
		t.Fatalf("provider 校验: %s", r1.Body.String())
	}
	// 空 goal 拒
	r2 := do(a, "POST", "/api/app/assistant/start", h, `{"goal":"  "}`)
	if strings.Contains(r2.Body.String(), `"ok":true`) {
		t.Fatalf("空 goal 应拒: %s", r2.Body.String())
	}

	calls := 0
	agentCompleterOverride = func(ctx context.Context, req llm.Request) (llm.Result, error) {
		calls++
		if calls == 1 {
			return llm.Result{ToolCalls: []llm.ToolCall{{ID: "c1", Name: "create_draft", Arguments: `{"title":"合成稿"}`}}}, nil
		}
		return llm.Result{Text: "已处理"}, nil
	}
	agentRunSync = true
	defer func() { agentCompleterOverride = nil; agentRunSync = false }()

	// 发起（confirm_each）→ 写工具停在待确认
	r3 := do(a, "POST", "/api/app/assistant/start", h, `{"goal":"写一篇合成稿","authMode":"confirm_each"}`)
	var created struct {
		OK     bool   `json:"ok"`
		RunID  string `json:"runId"`
		Status string `json:"status"`
	}
	_ = json.Unmarshal(r3.Body.Bytes(), &created)
	if !created.OK || created.RunID == "" {
		t.Fatalf("发起失败: %d %s", r3.Code, r3.Body.String())
	}
	rec := mem.AgentRuns[created.RunID]
	if rec.Origin != "manual" || rec.AuthMode != "confirm_each" {
		t.Fatalf("origin/authMode 口径: %+v", rec)
	}
	if rec.Status != "awaiting_confirm" {
		t.Fatalf("写工具应停待确认，得 %s body=%s", rec.Status, r3.Body.String())
	}
	// 确认（轮11 runs/decide 同口径）→ pending 被执行，状态离开待确认
	r4 := do(a, "POST", "/api/app/runs/decide", h, `{"runId":"`+created.RunID+`","approve":true}`)
	if !strings.Contains(r4.Body.String(), `"ok":true`) {
		t.Fatalf("确认失败: %s", r4.Body.String())
	}
	after := mem.AgentRuns[created.RunID]
	if after.Status == "awaiting_confirm" || after.Pending != nil {
		t.Fatalf("确认后应离开待确认: %+v", after)
	}
	// 三档之外的值 → unattended 缺省
	r5 := do(a, "POST", "/api/app/assistant/start", h, `{"goal":"再看看","authMode":"whatever"}`)
	var c2 struct {
		RunID    string `json:"runId"`
		AuthMode string `json:"authMode"`
	}
	_ = json.Unmarshal(r5.Body.Bytes(), &c2)
	if c2.AuthMode != "unattended" {
		t.Fatalf("缺省档应 unattended: %s", r5.Body.String())
	}
	// viewer 发起 403
	mem.Sessions["tokV"] = store.Session{MemberID: "m9", TenantID: "t1", WorkspaceID: "ws1", AccountID: "acc1", Role: "viewer", MemberName: "旁观"}
	vr := do(a, "POST", "/api/app/assistant/start", map[string]string{"Cookie": "beacon_session=tokV"}, `{"goal":"做事"}`)
	if vr.Code != 403 {
		t.Fatalf("viewer 应 403: %d %s", vr.Code, vr.Body.String())
	}
}
