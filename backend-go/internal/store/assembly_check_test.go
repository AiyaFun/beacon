package store

import (
	"context"
	"testing"
)

// 生产组装核查：PG store 必须实现 api 层全部 store 接口断言，否则对应 handler
// 会误触发 notMigrated 防御回退。本文件用编译期断言钉死（缺方法即编译失败）。
var (
	_ AgentRunStore         = (*Postgres)(nil)
	_ AgentData             = (*Postgres)(nil)
	_ WebAppStore           = (*Postgres)(nil)
	_ WorkflowsStore        = (*Postgres)(nil)
	_ StudioStore           = (*Postgres)(nil)
	_ StudioDraftStore      = (*Postgres)(nil)
	_ SkillsStore           = (*Postgres)(nil)
	_ PayWriteStore         = (*Postgres)(nil)
	_ PayStore              = (*Postgres)(nil)
	_ BillingStore          = (*Postgres)(nil)
	_ SessionStore          = (*Postgres)(nil)
	_ WorkflowRunWriteStore = (*Postgres)(nil)
	_ LlmLogStore           = (*Postgres)(nil)
	_ WorkflowRunReadStore  = (*Postgres)(nil)
	_ SettingsStore         = (*Postgres)(nil)
	_ ScheduleTickStore     = (*Postgres)(nil)
	_ NotifyStore           = (*Postgres)(nil)
	_ MemberStore           = (*Postgres)(nil)
	_ IngestStore           = (*Postgres)(nil)
	_ ExtensionStore        = (*Postgres)(nil)
	_ DeletionStore         = (*Postgres)(nil)
	_ DeletionExecutor      = (*Postgres)(nil)
	_ ApiTokenStore         = (*Postgres)(nil)
	_ AgentNoteStore        = (*Postgres)(nil)
	_ AgentArtifactStore    = (*Postgres)(nil)
	_ AuthLoginStore        = (*Postgres)(nil)
)

// 内存 store 同样断言（契约测试组装路径可达的依据）。
var (
	_ AgentRunStore         = (*Memory)(nil)
	_ AgentData             = (*Memory)(nil)
	_ WebAppStore           = (*Memory)(nil)
	_ WorkflowsStore        = (*Memory)(nil)
	_ StudioStore           = (*Memory)(nil)
	_ SkillsStore           = (*Memory)(nil)
	_ SettingsStore         = (*Memory)(nil)
	_ MemberStore           = (*Memory)(nil)
	_ BillingStore          = (*Memory)(nil)
	_ DeletionExecutor      = (*Memory)(nil)
	_ StudioDraftStore      = (*Memory)(nil)
	_ PayWriteStore         = (*Memory)(nil)
	_ PayStore              = (*Memory)(nil)
	_ SessionStore          = (*Memory)(nil)
	_ WorkflowRunWriteStore = (*Memory)(nil)
	_ LlmLogStore           = (*Memory)(nil)
	_ WorkflowRunReadStore  = (*Memory)(nil)
	_ ScheduleTickStore     = (*Memory)(nil)
	_ NotifyStore           = (*Memory)(nil)
	_ IngestStore           = (*Memory)(nil)
	_ ExtensionStore        = (*Memory)(nil)
	_ DeletionStore         = (*Memory)(nil)
	_ ApiTokenStore         = (*Memory)(nil)
	_ AgentNoteStore        = (*Memory)(nil)
	_ AgentArtifactStore    = (*Memory)(nil)
	_ AuthLoginStore        = (*Memory)(nil)
)

func TestMemoryNotifyOnce(t *testing.T) {
	m := NewMemory()
	ctx := context.Background()
	ref := "run1"
	row := NotificationRow{WorkspaceID: "ws1", Kind: "agent_run", RefID: &ref, Title: "t"}
	if err := m.CreateNotification(ctx, row, true); err != nil {
		t.Fatal(err)
	}
	if err := m.CreateNotification(ctx, row, true); err != nil {
		t.Fatal(err)
	}
	if len(m.Notifications) != 1 {
		t.Fatalf("once 应只写一条, got %d", len(m.Notifications))
	}
}

// api 层 ad-hoc 接口断言（ProvidersForLLM/BotByID/CreateBrowserTask/FindPayOrderByOutTradeNo）。
var (
	_ interface {
		ProvidersForLLM(context.Context, string) ([]KeysProvider, error)
	} = (*Postgres)(nil)
	_ interface {
		BotByID(context.Context, string) (*BotRec, error)
	} = (*Postgres)(nil)
	_ interface {
		CreateBrowserTask(context.Context, string, string, map[string]any, string) (string, string, error)
	} = (*Postgres)(nil)
	_ interface {
		FindPayOrderByOutTradeNo(context.Context, string) (*PayOrder, error)
	} = (*Postgres)(nil)
	_ interface {
		ListEnabledBots(context.Context) ([]BotRec, error)
	} = (*Postgres)(nil)
	_ interface {
		MarkSeen(context.Context, string, string, []string, string) ([]string, []string, error)
	} = (*Postgres)(nil)
)
