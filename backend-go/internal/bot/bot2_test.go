package bot

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

// 会话存储契约（内存实现全量验证；PG 实现同接口同口径，见 store/bot_conversation_pg.go）。
func runConversationContract(t *testing.T, s ConversationStore) {
	t.Helper()
	now := time.Unix(1700000000, 0)
	key := ChatKey{WorkspaceID: "ws1", IntegrationID: "i1", ChatID: "c1"}
	// 无效键：无状态模式不报错
	if st := s.Load(ChatKey{}, now); len(st.Turns) != 0 {
		t.Fatal("无效键应空状态")
	}
	if s.SetPending(ChatKey{}, PendingAsk{Kind: "account", Replay: "原话", Choices: []AccountChoice{{ID: "a1", Name: "甲"}}}, now) {
		t.Fatal("无效键 SetPending 应 false")
	}
	s.Touch(key, "group")
	if !s.BindAccount(key, "a1") {
		t.Fatal("BindAccount 应 true")
	}
	if !s.SetPending(key, PendingAsk{Kind: "account", Replay: "帮我看看", Choices: []AccountChoice{{ID: "a1", Name: "甲"}}}, now) {
		t.Fatal("SetPending 应 true")
	}
	st := s.Load(key, now.Add(time.Minute))
	if st.AccountID != "a1" || st.Pending == nil || st.Pending.Replay != "帮我看看" {
		t.Fatalf("load: %+v", st)
	}
	// 待答槽过期不再当回答
	if st := s.Load(key, now.Add(11*time.Minute)); st.Pending != nil {
		t.Fatal("待答槽 10 分钟后应过期")
	}
	s.AppendTurns(key, []BotTurn{{Role: "user", Content: "问"}, {Role: "assistant", Content: "答"}}, nil, now)
	if st := s.Load(key, now.Add(30*time.Minute)); len(st.Turns) != 2 {
		t.Fatalf("turns: %+v", st.Turns)
	}
	// turns 1h TTL 过期，绑定不随过期
	st = s.Load(key, now.Add(2*time.Hour))
	if len(st.Turns) != 0 || st.AccountID != "a1" {
		t.Fatalf("TTL: %+v", st)
	}
	s.ClearPending(key)
	s.Reset(key)
	if st := s.Load(key, now); st.AccountID != "a1" {
		t.Fatal("Reset 应保留绑定")
	}
	// TrimTurns 8 条 × 800
	many := []BotTurn{}
	for i := 0; i < 12; i++ {
		many = append(many, BotTurn{Role: "user", Content: strings.Repeat("字", 900)})
	}
	s.AppendTurns(key, many, nil, now)
	if st := s.Load(key, now); len(st.Turns) != 8 || len([]rune(st.Turns[0].Content)) != 800 {
		t.Fatalf("TrimTurns: %d 条", len(st.Turns))
	}
}

func TestConversationStoreContractMemory(t *testing.T) {
	runConversationContract(t, NewMemoryConversationStore())
}

type fakeDispatcher struct{ ran bool }

func (f *fakeDispatcher) Run(_ context.Context, req DispatchRequest) (string, error) {
	f.ran = true
	return "已派活：" + req.Text, nil
}
func (f *fakeDispatcher) Tasks(_ context.Context, _ DispatchRequest) (string, error) {
	return "一条在跑", nil
}
func (f *fakeDispatcher) Stop(_ context.Context, _ DispatchRequest) (string, error) {
	return "已终止", nil
}

// 自由对话走 Chat 注入（fake 上游级别）+ dispatch 纯接线。
func TestInboundChatAndDispatchWiring(t *testing.T) {
	now := time.Unix(1700000000, 0)
	svc := &InboundService{
		Store: NewMemoryConversationStore(),
		Now:   func() time.Time { return now },
		Chat: func(_ context.Context, req ChatRequest) (string, error) {
			if req.Text != "我该怎么写选题" {
				return "", errors.New("chat text 不对: " + req.Text)
			}
			return "建议这样写", nil
		},
	}
	ctx := context.Background()
	ictx := InboundContext{Provider: "feishu", IntegrationID: "i1", ChatID: "c1", SenderID: "u1"}
	reply, err := svc.Handle(ctx, "ws1", "/问 我该怎么写选题", ictx)
	if err != nil || reply != "建议这样写" {
		t.Fatalf("chat: %q %v", reply, err)
	}
	// 上下文应落会话（第二轮能带 turns）
	svc.Chat = func(_ context.Context, req ChatRequest) (string, error) {
		if len(req.Turns) != 2 {
			return "", errors.New("第二轮应带 2 条 turns")
		}
		return "接着说", nil
	}
	if reply, err := svc.Handle(ctx, "ws1", "你觉得哪个方向好", ictx); err != nil || reply != "接着说" {
		t.Fatalf("chat 二轮: %q %v", reply, err)
	}
	// Chat 未注入时如实 ErrNeedsEngine
	svc2 := &InboundService{Store: NewMemoryConversationStore(), Now: func() time.Time { return now }}
	if _, err := svc2.Handle(ctx, "ws1", "/问 点什么", ictx); !errors.Is(err, ErrNeedsEngine) {
		t.Fatalf("未注入 Chat 应 ErrNeedsEngine 得 %v", err)
	}
	// dispatch 纯接线
	fd := &fakeDispatcher{}
	svc.Dispatch = fd
	reply, err = svc.Handle(ctx, "ws1", "/执行 帮我写一篇笔记", ictx)
	if err != nil || !fd.ran || !strings.Contains(reply, "已派活") {
		t.Fatalf("dispatch: %q %v", reply, err)
	}
	if reply, err := svc.Handle(ctx, "ws1", "/任务", ictx); err != nil || reply != "一条在跑" {
		t.Fatalf("tasks: %q %v", reply, err)
	}
	if _, err := svc2.Handle(ctx, "ws1", "/执行 干活", ictx); !errors.Is(err, ErrNeedsEngine) {
		t.Fatalf("未注入 Dispatch 应 ErrNeedsEngine 得 %v", err)
	}
}
