package bot

// handleInbound 接线：对位 TS lib/bot/router.ts handleInbound 的可迁骨架。
// 串行（同会话一把锁）→ touch → 载会话 → 消费待答槽（命中账号名则原话重放、
// 重放轮不再挂待答）→ Decide 纯路由 → 纯回复回执；命令/对话/派活等执行体
// 依赖 agent/LLM/采集引擎，未迁部分一律 ErrNeedsEngine（调用方回 501）。
// 回复发送经 ReplySender 接口：真平台发送（access_token 回复 API 等）未迁，
// 生产默认 NotMigratedSender；企微被动回复（响应体加密 XML）是例外，见 api 层。

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"time"
)

// ErrNeedsEngine 决策已定、执行体未迁（agent 引擎/LLM 对话/采集/派活）。
var ErrNeedsEngine = errors.New("bot: inbound engine not migrated")

// ReplySender 回复发送面。真实现（各平台回复 API）待联调。
type ReplySender interface {
	Send(ctx context.Context, key ChatKey, text string) error
}

// ErrSendNotMigrated 平台发送凭据未就位（配置闸门）：有凭据走 PlatformSender 真发，无凭据明确报错不假发。
var ErrSendNotMigrated = errors.New("bot: platform reply send not migrated")

// NotMigratedSender 生产默认发送端：如实报未迁，绝不假装已发。
type NotMigratedSender struct{}

func (NotMigratedSender) Send(context.Context, ChatKey, string) error { return ErrSendNotMigrated }

// FakeSender 契约测试用假发送端：记录每条发出的回复。
type FakeSender struct {
	Sent []SentMessage
}

// SentMessage 一条已发回复。
type SentMessage struct {
	Key  ChatKey
	Text string
}

func (f *FakeSender) Send(_ context.Context, key ChatKey, text string) error {
	f.Sent = append(f.Sent, SentMessage{Key: key, Text: text})
	return nil
}

// ChatRequest 自由对话请求（cmdChat 的可迁面：上下文轮次由会话存储带入）。
type ChatRequest struct {
	WorkspaceID     string
	AccountID       string
	AgentTemplateID string
	Turns           []BotTurn
	Text            string
}

// ChatFunc 自由对话执行体：接 llm 上游层 Complete；nil = 未接线（回 ErrNeedsEngine）。
type ChatFunc func(ctx context.Context, req ChatRequest) (string, error)

// DispatchRequest dispatch 派活请求（/执行 /任务 /终止 的纯接线面）。
type DispatchRequest struct {
	WorkspaceID string
	Key         ChatKey
	Text        string // /执行 的原话（tasks/stop 为空）
	SenderID    string
}

// Dispatcher dispatch 执行体：起任务/看进度/终止。nil = 未接线（回 ErrNeedsEngine）。
// 真实现要成员身份绑定（OA 身份→memberId）后才能按其权限派活，未就位前不许假装派了。
type Dispatcher interface {
	Run(ctx context.Context, req DispatchRequest) (string, error)
	Tasks(ctx context.Context, req DispatchRequest) (string, error)
	Stop(ctx context.Context, req DispatchRequest) (string, error)
}

// InboundService 入站服务（依赖注入：会话存储/白名单/账号表）。
type InboundService struct {
	Store      ConversationStore
	AllowOf    func(integrationID string) []string
	AccountsOf func(workspaceID string) []AccountChoice
	Chat       ChatFunc
	Dispatch   Dispatcher
	Now        func() time.Time
	mu         *KeyedMutex
}

func (s *InboundService) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s *InboundService) serializer() *KeyedMutex {
	if s.mu == nil {
		s.mu = NewKeyedMutex()
	}
	return s.mu
}

// Handle 处理一条入站文本，返回应回复的文本；执行体未迁时回 ErrNeedsEngine。
func (s *InboundService) Handle(ctx context.Context, workspaceID, rawText string, ictx InboundContext) (string, error) {
	key := ChatKey{WorkspaceID: workspaceID, IntegrationID: ictx.IntegrationID, ChatID: ictx.ChatID}
	if key.valid() {
		unlock := s.serializer().Lock(key.id())
		defer unlock()
	}
	return s.handleNow(ctx, workspaceID, rawText, ictx, replayOpts{})
}

type replayOpts struct {
	forcedAccountID string
	replayed        bool
}

var slashAccountOnlyRe = regexp.MustCompile(`^/账号(?:\s|$)`)

func (s *InboundService) handleNow(ctx context.Context, workspaceID, rawText string, ictx InboundContext, opts replayOpts) (string, error) {
	text := strings.TrimSpace(rawText)
	key := ChatKey{WorkspaceID: workspaceID, IntegrationID: ictx.IntegrationID, ChatID: ictx.ChatID}
	chatType := "unknown"
	if ictx.GroupKnown {
		if ictx.IsGroup {
			chatType = "group"
		} else {
			chatType = "p2p"
		}
	}
	s.Store.Touch(key, chatType)
	loaded := s.Store.Load(key, s.now())
	// 待答槽只等一条：这条消息进来就消费，答没答上都消费（重放轮不消费）。
	var pending *PendingAsk
	if !opts.replayed {
		pending = loaded.Pending
		if pending != nil {
			s.Store.ClearPending(key)
		}
	}
	boundID := loaded.AccountID
	if opts.forcedAccountID != "" {
		boundID = opts.forcedAccountID
	}
	allow := []string{}
	if s.AllowOf != nil {
		allow = s.AllowOf(ictx.IntegrationID)
	}

	// 接住上一条反问的回答：解析成账号 → 原话整句重放（排在斜杠之前）。
	if pending != nil && pending.Kind == "account" {
		if hit := MatchAccountAnswer(pending.Choices, text); hit != nil {
			pinning := slashAccountOnlyRe.MatchString(text)
			if pinning {
				s.Store.BindAccount(key, hit.ID)
			}
			body, err := s.handleNow(ctx, workspaceID, pending.Replay, ictx, replayOpts{forcedAccountID: hit.ID, replayed: true})
			if err != nil {
				return "", err
			}
			var head string
			if pinning {
				head = "✅ 本群当前账号已切到「" + hit.Name + "」，之后的对话、体检、收录都记到它名下。接着办你刚才那句「" + QuoteSaid(pending.Replay) + "」："
			} else {
				head = "（接着你刚才那句「" + QuoteSaid(pending.Replay) + "」，这次用「" + hit.Name + "」"
				if loaded.AccountID != hit.ID {
					head += "；本群以后都用它就发「/账号 " + hit.Name + "」"
				}
				head += "）"
			}
			return head + "\n" + body, nil
		}
	}

	// /重置 与 /账号 是纯会话命令，先于 Decide 的引擎闸处理。
	if intent, ok := ParseSlash(text); ok {
		switch intent.Cmd {
		case "reset":
			if !IsCommandAllowed(CmdAllowKey("reset"), allow) {
				return DeniedText(CmdAllowKey("reset"), allow), nil
			}
			s.Store.Reset(key)
			return "已清掉对话上下文，接下来是全新一轮。（账号绑定保留）", nil
		case "account":
			if s.AccountsOf == nil {
				return "", ErrNeedsEngine // 账号表未接线：不假装工作区没有账号
			}
			if !IsCommandAllowed(CmdAllowKey("account"), allow) {
				return DeniedText(CmdAllowKey("account"), allow), nil
			}
			return s.cmdAccount(workspaceID, intent.Arg, key, boundID), nil
		}
	}

	d := Decide(text, allow, ictx)
	if d.Reply != "" && !d.NeedsEngine {
		return d.Reply, nil
	}
	if d.NeedsEngine {
		switch d.Cmd {
		case "chat":
			if s.Chat == nil {
				return "", ErrNeedsEngine
			}
			chatText := d.Arg
			if chatText == "" {
				chatText = text
			}
			reply, err := s.Chat(ctx, ChatRequest{
				WorkspaceID: workspaceID, AccountID: boundID, AgentTemplateID: loaded.AgentTemplateID,
				Turns: loaded.Turns, Text: chatText,
			})
			if err != nil {
				return "", err
			}
			s.Store.AppendTurns(key, []BotTurn{{Role: "user", Content: chatText}, {Role: "assistant", Content: reply}}, loaded.Turns, s.now())
			return reply, nil
		case "run", "tasks", "stop":
			if s.Dispatch == nil {
				return "", ErrNeedsEngine
			}
			req := DispatchRequest{WorkspaceID: workspaceID, Key: key, SenderID: ictx.SenderID}
			switch d.Cmd {
			case "run":
				req.Text = text
				return s.Dispatch.Run(ctx, req)
			case "tasks":
				return s.Dispatch.Tasks(ctx, req)
			default:
				return s.Dispatch.Stop(ctx, req)
			}
		}
		return "", ErrNeedsEngine
	}
	return d.Reply, nil
}

// cmdAccount 对位 cmdAccount（文案逐字；resolveAccount 的 askAccount 待答
// 挂接在引擎类命令路径上，本纯命令只回 resolve 的话）。
func (s *InboundService) cmdAccount(workspaceID, name string, key ChatKey, boundID string) string {
	var accounts []AccountChoice
	if s.AccountsOf != nil {
		accounts = s.AccountsOf(workspaceID)
	}
	if len(accounts) == 0 {
		return "这个工作区还没有创作者账号，先去烽火台建一个。"
	}
	if strings.TrimSpace(name) == "" {
		var head string
		var current *AccountChoice
		for i := range accounts {
			if accounts[i].ID == boundID {
				current = &accounts[i]
			}
		}
		switch {
		case current != nil:
			head = "本群当前账号：" + AccountLine(*current)
		case len(accounts) == 1:
			head = "本群还没绑定账号，默认用唯一账号 " + AccountLine(accounts[0])
		default:
			head = "本群还没绑定账号，多账号情况下我不会替你猜。"
		}
		return head + "\n工作区里的账号：" + joinLines(accounts) + "\n切换：/账号 名字"
	}
	r := ResolveAccount(accounts, name, "")
	if !r.OK {
		return r.Message
	}
	if !s.Store.BindAccount(key, r.Account.ID) {
		return "这个渠道记不住绑定（缺会话信息）。本次可用「/分析 " + r.Account.Name + "」直接指定。"
	}
	return "✅ 本群当前账号已切到 " + AccountLine(*r.Account) + "。之后的对话、体检、收录都记到它名下。"
}

// AskAccount 对位 pending.askAccount：把反问挂进待答槽；挂不上就只回原话
// （少一句承诺不是少一条路：/账号 始终可用）。
func (s *InboundService) AskAccount(key ChatKey, replay string, r AccountResolution) string {
	if len(r.Choices) == 0 || strings.TrimSpace(replay) == "" {
		return r.Message
	}
	stored := s.Store.SetPending(key, PendingAsk{Kind: "account", Replay: replay, Choices: r.Choices}, s.now())
	if !stored {
		return r.Message
	}
	return r.Message + "\n或者直接回我一个账号名，我就按它接着办你刚才那句「" + QuoteSaid(replay) + "」。"
}

// HandleAndSend 处理并经 sender 发出（fake 发送端契约测试走这里）。
func (s *InboundService) HandleAndSend(ctx context.Context, sender ReplySender, workspaceID, rawText string, ictx InboundContext) (string, error) {
	reply, err := s.Handle(ctx, workspaceID, rawText, ictx)
	if err != nil {
		return "", err
	}
	key := ChatKey{WorkspaceID: workspaceID, IntegrationID: ictx.IntegrationID, ChatID: ictx.ChatID}
	if err := sender.Send(ctx, key, reply); err != nil {
		return reply, err
	}
	return reply, nil
}
