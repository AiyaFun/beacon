package api

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"iyunci.cn/beacon/internal/llm"
)

// POST /api/v1/runs 打通到 fake Completer 级别：建 run 落库→执行环跑完→GET 读真实 steps。
func TestV1RunsCreateWithFakeCompleter(t *testing.T) {
	a, mem := testApp(t)
	calls := 0
	agentCompleterOverride = func(ctx context.Context, req llm.Request) (llm.Result, error) {
		calls++
		if calls == 1 {
			return llm.Result{ToolCalls: []llm.ToolCall{{ID: "c1", Name: "list_topics", Arguments: "{}"}}}, nil
		}
		return llm.Result{Text: "没有选题"}, nil
	}
	agentRunSync = true
	defer func() { agentCompleterOverride = nil; agentRunSync = false }()

	h := map[string]string{"Authorization": "Bearer bck_testtoken123"}
	rec := do(a, "POST", "/api/v1/runs", h, `{"goal":"看看有什么选题"}`)
	if rec.Code != 200 {
		t.Fatalf("POST 应 200: %d %s", rec.Code, rec.Body.String())
	}
	var created struct {
		OK     bool   `json:"ok"`
		RunID  string `json:"runId"`
		Status string `json:"status"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &created)
	if !created.OK || created.RunID == "" || created.Status != "awaiting_confirm" && created.Status != "done" {
		t.Fatalf("created: %+v body=%s", created, rec.Body.String())
	}
	// api 强制 confirm_each：list_topics 是只读工具不停，直接 done
	if created.Status != "done" {
		t.Fatalf("只读工具应直接 done，得 %s", created.Status)
	}
	rec = do(a, "GET", "/api/v1/runs/"+created.RunID, h, "")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "list_topics") {
		t.Fatalf("GET 应带真实 steps: %d %s", rec.Code, rec.Body.String())
	}
	if len(mem.AgentRuns) != 1 {
		t.Fatalf("run 应落库: %d", len(mem.AgentRuns))
	}
	// 无 goal → 400
	rec = do(a, "POST", "/api/v1/runs", h, `{"goal":"  "}`)
	if rec.Code != 400 {
		t.Fatalf("空 goal 应 400 得 %d", rec.Code)
	}
	// 终止
	rec = do(a, "DELETE", "/api/v1/runs/"+created.RunID, h, "")
	if rec.Code != 200 {
		t.Fatalf("DELETE 应 200: %d %s", rec.Code, rec.Body.String())
	}
}

// 无可用渠道时 POST 仍 501（绝不假装开始）。
func TestV1RunsCreateNoChannel501(t *testing.T) {
	a, _ := testApp(t)
	agentCompleterOverride = nil
	h := map[string]string{"Authorization": "Bearer bck_testtoken123"}
	rec := do(a, "POST", "/api/v1/runs", h, `{"goal":"做事"}`)
	if rec.Code != 501 {
		t.Fatalf("无渠道应 501 得 %d %s", rec.Code, rec.Body.String())
	}
}
