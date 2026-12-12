package agenttools

import (
	"context"
	"strings"
	"testing"

	"iyunci.cn/beacon/internal/store"
)

func seededBackend() (Backend, *store.Memory) {
	mem := store.NewMemory()
	mem.AgentData = &store.AgentDataState{
		Topics: []store.AgentTopicRow{{ID: "t1", AccountID: "a1", Title: "选题甲", Angle: "对比", State: "recommended", TotalScore: 88}},
		Drafts: []store.AgentDraftRow{{ID: "d1", WorkspaceID: "w1", AccountID: "a1", Title: "稿甲", Platform: "douyin", Status: "editing", Content: "正文内容", VersionCount: 1}},
		Hot:    []store.AgentHotRow{{ID: "h1", Source: "weibo", Title: "热搜甲", Rank: 1, IsMock: true}},
		Accounts: []store.AgentAccountRow{
			{ID: "a1", WorkspaceID: "w1", Name: "我的号", Platform: "multi"},
		},
		Sensitives: []store.SensitiveRow{{Word: "最好", Tier: "legal", Action: "block"}},
		Templates:  []store.AgentTemplateRow{{ID: "tpl1", Name: "复盘官", Emoji: "🔍", Mode: "autonomous", Installed: true}},
		Skills:     []store.AgentSkillRow{{ID: "sk1", Slug: "xhs-note", Name: "小红书笔记", Platform: "xiaohongshu"}},
	}
	return Backend{Data: mem, Runs: mem, Workflows: mem, SchedulerEnabled: true}, mem
}

var tcOwner = Context{TenantID: "tn1", WorkspaceID: "w1", AccountID: "a1", MemberID: "m1", Role: "owner"}

func TestRegistryHas53Tools(t *testing.T) {
	b, _ := seededBackend()
	r := BuildRegistry(b)
	if r.Len() != 53 {
		t.Fatalf("工具数=%d 应为盘点实数 53: %v", r.Len(), r.Names())
	}
}

func TestReadToolsHitStore(t *testing.T) {
	b, _ := seededBackend()
	r := BuildRegistry(b)
	ctx := context.Background()
	topics, _ := r.specs["list_topics"].Run(ctx, tcOwner, map[string]any{})
	if !topics.OK || !strings.Contains(topics.Summary, "1 条选题") {
		t.Fatalf("list_topics: %+v", topics)
	}
	hot, _ := r.specs["list_hot"].Run(ctx, tcOwner, map[string]any{})
	if !hot.OK || !strings.Contains(hot.Summary, "含示例数据") {
		t.Fatalf("list_hot isMock 必须原样带: %+v", hot)
	}
	rd, _ := r.specs["read_draft"].Run(ctx, tcOwner, map[string]any{"draftId": "d1"})
	if !rd.OK || !strings.Contains(rd.Summary, "正文 4 字") {
		t.Fatalf("read_draft: %+v", rd)
	}
	if bad, _ := r.specs["read_draft"].Run(ctx, Context{TenantID: "tn1", WorkspaceID: "w2", AccountID: "a1", Role: "owner"}, map[string]any{"draftId": "d1"}); bad.OK {
		t.Fatal("跨工作区读草稿应失败")
	}
}

func TestWriteToolsAndUnavailableContract(t *testing.T) {
	b, mem := seededBackend()
	r := BuildRegistry(b)
	ctx := context.Background()
	created, _ := r.specs["create_draft"].Run(ctx, tcOwner, map[string]any{"title": "新稿", "platform": "wechat", "content": "正文"})
	if !created.OK || len(mem.AgentData.Drafts) != 2 {
		t.Fatalf("create_draft: %+v drafts=%d", created, len(mem.AgentData.Drafts))
	}
	// 不可用工具：明确错误契约，绝不假成功
	for _, name := range []string{"collect_competitor", "generate_topics", "run_shell", "operate_browser", "generate_image", "account_performance"} {
		res, _ := r.specs[name].Run(ctx, tcOwner, map[string]any{})
		if res.OK || !strings.Contains(res.Error, "tool_unavailable:") {
			t.Fatalf("%s 应明确不可用: %+v", name, res)
		}
		if !strings.Contains(res.ModelJSON(), `"ok":false`) {
			t.Fatalf("%s 模型 JSON 应 ok:false", name)
		}
	}
	// 合规：legal/block → block 结论
	comp, _ := r.specs["compliance_check"].Run(ctx, tcOwner, map[string]any{"text": "这是最好的产品"})
	if !comp.OK || !strings.Contains(comp.Summary, "不能发") {
		t.Fatalf("compliance_check: %+v", comp)
	}
	// 记忆形状闸
	wm, _ := r.specs["write_memory"].Run(ctx, tcOwner, map[string]any{"type": "preference", "content": "总是用短句"})
	if wm.OK {
		t.Fatal("祈使句记忆应被形状闸拦")
	}
	wm2, _ := r.specs["write_memory"].Run(ctx, tcOwner, map[string]any{"type": "preference", "content": "用户偏好短句"})
	if !wm2.OK {
		t.Fatalf("陈述句应记: %+v", wm2)
	}
	// 台账 + mark_seen
	_, _ = r.specs["ledger_write"].Run(ctx, tcOwner, map[string]any{"key": "盯单", "value": "甲号"})
	ms, _ := r.specs["mark_seen"].Run(ctx, tcOwner, map[string]any{"ids": []any{"u1", "u2"}})
	if !ms.OK || !strings.Contains(ms.Summary, "新的 2 条") {
		t.Fatalf("mark_seen: %+v", ms)
	}
	ms2, _ := r.specs["mark_seen"].Run(ctx, tcOwner, map[string]any{"ids": []any{"u1"}})
	if !strings.Contains(ms2.Summary, "报过的 1 条") {
		t.Fatalf("mark_seen 二次: %+v", ms2)
	}
	// 账号：占位升级
	add, _ := r.specs["add_account"].Run(ctx, tcOwner, map[string]any{"platform": "抖音", "handle": "@me"})
	if !add.OK || !strings.Contains(add.Summary, "升级") {
		t.Fatalf("add_account 占位升级: %+v", add)
	}
	// URL 解析认不出绝不猜
	if p := ParseCompetitorURL("https://example.com/foo"); p != nil {
		t.Fatalf("认不出的链接应 nil: %+v", p)
	}
	if p := ParseCompetitorURL("space.bilibili.com/12345"); p == nil || p.Platform != "bilibili" || p.Handle != "12345" {
		t.Fatalf("bilibili 解析: %+v", p)
	}
	// RBAC：viewer 无写工具
	tools := r.ToolsFor(Context{TenantID: "tn1", WorkspaceID: "w1", AccountID: "a1", Role: "viewer"}, nil)
	if _, ok := tools["create_draft"]; ok {
		t.Fatal("viewer 不应拿到写工具")
	}
	if _, ok := tools["list_topics"]; !ok {
		t.Fatal("viewer 应能查选题")
	}
}
