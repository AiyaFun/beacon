package api

import (
	"context"
	"testing"

	"iyunci.cn/beacon/internal/config"
	"iyunci.cn/beacon/internal/llm"
	"iyunci.cn/beacon/internal/store"
	"log/slog"
)

// WorkerRunner 承接面：内存组装可建、Complete 对不存在 run 如实报错（不假跑）、Tools 可建。
func TestWorkerRunnerAssembly(t *testing.T) {
	app := New(config.Config{}, store.NewMemory(), slog.Default())
	r := app.WorkerRunner()
	if r == nil || r.Complete == nil || r.Tools == nil {
		t.Fatal("WorkerRunner 组装不完整")
	}
	if _, err := r.Complete(context.Background(), llm.Request{RunID: "nope"}); err == nil {
		t.Fatal("不存在 run 应如实报错")
	}
	tools, _, err := r.Tools(context.Background(), store.AgentRunRecord{ID: "r1", WorkspaceID: "ws1", AccountID: "a1", MemberID: "m1"})
	if err != nil || len(tools) == 0 {
		t.Fatalf("Tools 应可建: %v len=%d", err, len(tools))
	}
}
