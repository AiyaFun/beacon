package bot

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func testService() (*InboundService, *MemoryConversationStore) {
	st := NewMemoryConversationStore()
	svc := &InboundService{Store: st, Now: func() time.Time { return time.Unix(1700000000, 0) },
		AccountsOf: func(string) []AccountChoice {
			return []AccountChoice{{ID: "a1", Name: "开口鸭", Platform: "douyin"}, {ID: "a2", Name: "闭口鱼", Platform: "xiaohongshu"}}
		}}
	return svc, st
}

var testCtx = InboundContext{Provider: "feishu", IntegrationID: "i1", ChatID: "c1", SenderID: "u1"}

func TestInboundHelpAndFakeSend(t *testing.T) {
	svc, _ := testService()
	sender := &FakeSender{}
	reply, err := svc.HandleAndSend(context.Background(), sender, "ws1", "/帮助", testCtx)
	if err != nil || !strings.Contains(reply, "/热点") && !strings.Contains(reply, "帮助") {
		t.Fatalf("help 纯回复: %v %q", err, reply)
	}
	if len(sender.Sent) != 1 || sender.Sent[0].Text != reply {
		t.Fatalf("fake 发送端应记录一条: %+v", sender.Sent)
	}
	if _, err := svc.Handle(context.Background(), "ws1", "/热点", testCtx); !errors.Is(err, ErrNeedsEngine) {
		t.Fatalf("引擎类命令应闸门: %v", err)
	}
	if err := (NotMigratedSender{}).Send(context.Background(), ChatKey{}, "x"); !errors.Is(err, ErrSendNotMigrated) {
		t.Fatal("真发送端未迁应如实报")
	}
}

func TestInboundAccountAndReset(t *testing.T) {
	svc, st := testService()
	out, err := svc.Handle(context.Background(), "ws1", "/账号 开口鸭", testCtx)
	if err != nil || !strings.Contains(out, "✅ 本群当前账号已切到 开口鸭（抖音）") {
		t.Fatalf("切账号: %v %q", err, out)
	}
	key := ChatKey{WorkspaceID: "ws1", IntegrationID: "i1", ChatID: "c1"}
	if st.Load(key, svc.now()).AccountID != "a1" {
		t.Fatal("绑定应落会话存储")
	}
	out, _ = svc.Handle(context.Background(), "ws1", "/账号", testCtx)
	if !strings.Contains(out, "本群当前账号：开口鸭（抖音）") {
		t.Fatalf("看当前: %q", out)
	}
	st.AppendTurns(key, []BotTurn{{Role: "user", Content: "问题"}}, nil, svc.now())
	out, _ = svc.Handle(context.Background(), "ws1", "/重置", testCtx)
	if !strings.Contains(out, "已清掉对话上下文") {
		t.Fatalf("重置: %q", out)
	}
	loaded := st.Load(key, svc.now())
	if len(loaded.Turns) != 0 || loaded.AccountID != "a1" {
		t.Fatalf("重置清上下文保留绑定: %+v", loaded)
	}
}

func TestInboundPendingReplay(t *testing.T) {
	svc, st := testService()
	key := ChatKey{WorkspaceID: "ws1", IntegrationID: "i1", ChatID: "c1"}
	// 模拟引擎命令反问：挂待答（原话用纯回复命令 /帮助 以验证重放拼装）
	ask := svc.AskAccount(key, "/帮助", AccountResolution{Message: "是哪个账号？", Choices: []AccountChoice{{ID: "a1", Name: "开口鸭", Platform: "douyin"}, {ID: "a2", Name: "闭口鱼", Platform: "xiaohongshu"}}})
	if !strings.Contains(ask, "或者直接回我一个账号名，我就按它接着办你刚才那句「/帮助」。") {
		t.Fatalf("askAccount 文案: %q", ask)
	}
	out, err := svc.Handle(context.Background(), "ws1", "开口鸭", testCtx)
	if err != nil || !strings.HasPrefix(out, "（接着你刚才那句「/帮助」，这次用「开口鸭」") {
		t.Fatalf("重放拼装: %v %q", err, out)
	}
	if st.Load(key, svc.now()).AccountID != "" {
		t.Fatal("只回名字不该 pin 绑定")
	}
	// 待答只等一条：已消费，再发名字走普通路由（兜底 ingest → 引擎闸）
	if _, err := svc.Handle(context.Background(), "ws1", "开口鸭", testCtx); !errors.Is(err, ErrNeedsEngine) {
		t.Fatalf("待答消费后不应再重放: %v", err)
	}
	// /账号 X 回答 = pin + 重放
	_ = svc.AskAccount(key, "/帮助", AccountResolution{Message: "是哪个账号？", Choices: []AccountChoice{{ID: "a2", Name: "闭口鱼", Platform: "xiaohongshu"}}})
	out, err = svc.Handle(context.Background(), "ws1", "/账号 闭口鱼", testCtx)
	if err != nil || !strings.Contains(out, "✅ 本群当前账号已切到「闭口鱼」") {
		t.Fatalf("pin 重放: %v %q", err, out)
	}
	if st.Load(key, svc.now()).AccountID != "a2" {
		t.Fatal("/账号 回答应 pin")
	}
}

func TestMatchAnswerAndTrim(t *testing.T) {
	choices := []AccountChoice{{ID: "a1", Name: "开口鸭"}, {ID: "a2", Name: "闭口鱼"}}
	if MatchAccountAnswer(choices, "用开口鸭吧") == nil || MatchAccountAnswer(choices, "开口鸭的运营复盘") != nil {
		t.Fatal("全等匹配口径错（剥客套认、包含不认）")
	}
	if MatchAccountAnswer(choices, "/分析 闭口鱼") == nil {
		t.Fatal("/分析 名字也是回答")
	}
	turns := TrimTurns([]BotTurn{{Role: "user", Content: strings.Repeat("x", 900)}, {Role: "bad", Content: "y"}, {Role: "assistant", Content: "z"}})
	if len(turns) != 2 || len([]rune(turns[0].Content)) != MaxTurnChars {
		t.Fatalf("trimTurns: %+v", turns)
	}
	st := NewMemoryConversationStore()
	key := ChatKey{WorkspaceID: "w", IntegrationID: "i", ChatID: "c"}
	now := time.Unix(1700000000, 0)
	st.AppendTurns(key, []BotTurn{{Role: "user", Content: "hi"}}, nil, now)
	if got := st.Load(key, now.Add(30*time.Minute)); len(got.Turns) != 1 {
		t.Fatal("TTL 内应有上下文")
	}
	if got := st.Load(key, now.Add(2*time.Hour)); len(got.Turns) != 0 {
		t.Fatal("静默 1h 后视为新会话")
	}
	if st.SetPending(ChatKey{WorkspaceID: "w"}, PendingAsk{Kind: "account", Replay: "/x", Choices: choices}, now) {
		t.Fatal("无会话标识存不下待答（调用方不许承诺）")
	}
}
