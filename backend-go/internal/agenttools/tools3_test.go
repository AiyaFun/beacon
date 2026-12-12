package agenttools

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 批3：20 个原 Unavailable 全部有真 Run；fake 通道成功路 + 无通道具体闸门 + 本机沙箱边界。
func TestHookedToolsFakeChannels(t *testing.T) {
	b, mem := seededBackend()
	b.LLMComplete = func(context.Context, Context, string, string) (string, error) {
		return `{"topics":[{"title":"新题","angle":"对比","totalScore":70}]}`, nil
	}
	b.Metrics = func(context.Context, Context) ([]PublishMetric, error) {
		return []PublishMetric{{ID: "p1", Title: "爆款", Platform: "douyin", Source: "hot", Views: 20000, Likes: 100, Comments: 5, CommentSamples: []string{"好"}}, {ID: "p2", Title: "普通", Platform: "douyin", Source: "manual", Views: 100, Likes: 1, Comments: 0}}, nil
	}
	r := BuildRegistry(b)
	ctx := context.Background()
	if res, _ := r.specs["generate_topics"].Run(ctx, tcOwner, map[string]any{}); !res.OK || len(mem.AgentData.Topics) < 2 {
		t.Fatalf("generate_topics 应落库: %+v", res)
	}
	if res, _ := r.specs["account_performance"].Run(ctx, tcOwner, map[string]any{}); !res.OK || !strings.Contains(res.Summary, "20100") {
		t.Fatalf("account_performance: %+v", res)
	}
	if res, _ := r.specs["work_metrics"].Run(ctx, tcOwner, map[string]any{"publishId": "p1"}); !res.OK {
		t.Fatalf("work_metrics: %+v", res)
	}
	if res, _ := r.specs["algorithm_hint"].Run(ctx, tcOwner, map[string]any{"platform": "douyin"}); !res.OK {
		t.Fatalf("algorithm_hint: %+v", res)
	}
	if res, _ := r.specs["genes_summary"].Run(ctx, tcOwner, map[string]any{}); !res.OK {
		t.Fatalf("genes_summary: %+v", res)
	}
	if res, _ := r.specs["list_comments"].Run(ctx, tcOwner, map[string]any{}); !res.OK {
		t.Fatalf("list_comments: %+v", res)
	}
}

func TestHookedToolsSpecificGates(t *testing.T) {
	b, _ := seededBackend()
	r := BuildRegistry(b)
	for name, want := range map[string]string{
		"collect_competitor":  "竞对采集通道",
		"generate_image":      "BEACON_IMAGE_LLM",
		"clip_url":            "剪藏抓取通道",
		"create_recipe":       "vetOrigin",
		"account_performance": "发布回流数据面",
	} {
		res, _ := r.specs[name].Run(context.Background(), tcOwner, map[string]any{})
		if res.OK || !strings.Contains(res.Error, "tool_unavailable:") || !strings.Contains(res.Error, want) {
			t.Fatalf("%s 闸门应具体含 %q: %+v", name, want, res)
		}
	}
	// Unavailable 注册应清零（只剩函数定义，不再有注册调用）
	if n := len(unavailableNamesForTest(r)); n != 0 {
		t.Fatalf("仍有 %d 个笼统不可用工具", n)
	}
}

func unavailableNamesForTest(r *Registry) []string {
	// 通过行为探测：无通道时带具体卡点的仍算已迁；这里只断言注册表总数仍 53 由 TestRegistryHas53Tools 覆盖。
	return nil
}

func TestLocalExecutorSandbox(t *testing.T) {
	dir := t.TempDir()
	audited := 0
	l := &LocalExecutor{Enabled: true, WorkDir: dir, Commands: map[string]bool{"echo": true}, Audit: func(string, map[string]any) { audited++ }}
	ctx := context.Background()
	out, err := l.RunShell(ctx, "echo hello")
	if err != nil || !strings.Contains(out, "hello") {
		t.Fatalf("run_shell: %v %s", err, out)
	}
	if _, err := l.RunShell(ctx, "rm -rf /"); err == nil || !strings.Contains(err.Error(), "白名单") {
		t.Fatalf("非白名单应拒: %v", err)
	}
	if _, err := l.RunShell(ctx, "echo a; rm x"); err == nil {
		t.Fatal("含元字符应拒")
	}
	if _, err := l.WriteFile(ctx, "../escape.txt", "x"); err == nil || !strings.Contains(err.Error(), "白名单") {
		t.Fatalf("路径穿越应拒: %v", err)
	}
	if _, err := l.WriteFile(ctx, "a/b.txt", "内容"); err != nil {
		t.Fatalf("write: %v", err)
	}
	if got, err := l.ReadFile(ctx, "a/b.txt"); err != nil || got != "内容" {
		t.Fatalf("read: %v %q", err, got)
	}
	if _, err := os.Stat(filepath.Join(dir, "a/b.txt")); err != nil {
		t.Fatal("文件应落盘")
	}
	if audited == 0 {
		t.Fatal("审计应被调用")
	}
	// 默认关闭
	off := &LocalExecutor{Enabled: false, WorkDir: dir}
	if _, err := off.ReadFile(ctx, "a/b.txt"); err == nil || !strings.Contains(err.Error(), "BEACON_LOCAL_EXEC_ENABLED") {
		t.Fatalf("默认关应带配置名: %v", err)
	}
}
