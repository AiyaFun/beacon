package bot

// 会话存储：对位 TS lib/bot/conversation.ts + accounts.ts/pending.ts 的纯面。
// 口径：上下文按 (集成, 会话) 存不按人存；静默 1h 视为新会话（绑定不随 TTL
// 过期）；只留最近 8 条、每条截 800；待答槽只等一条、10 分钟 TTL、存原话重放。
// 本文件给 ConversationStore 接口 + 内存实现（契约测试/单机）；PG 实现待
// BotConversation 表接线（见方案清单），生产 webhook 仍以 TS 为准。

import (
	"regexp"
	"strings"
	"sync"
	"time"
)

const (
	BotChatTTLMS     = 60 * 60 * 1000
	MaxTurns         = 8
	MaxTurnChars     = 800
	PendingTTLMS     = 10 * 60 * 1000
	PendingReplayMax = 1000
)

// BotTurn 对位 BotTurn。
type BotTurn struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// AccountChoice 对位候选账号（Platform 为 key，展示名由 AccountLine 拼）。
type AccountChoice struct {
	ID, Name, Platform string
}

// AccountLine 对位 accountLine：名字（平台中文名）。
func AccountLine(a AccountChoice) string {
	return a.Name + "（" + PlatformNameCN(a.Platform) + "）"
}

// PlatformNameCN 平台中文名子集（查不到原样回 key）。
func PlatformNameCN(key string) string {
	switch key {
	case "douyin":
		return "抖音"
	case "xiaohongshu":
		return "小红书"
	case "wechat":
		return "公众号"
	case "bilibili":
		return "B站"
	case "shipinhao":
		return "视频号"
	case "x":
		return "X"
	case "youtube":
		return "YouTube"
	case "tiktok":
		return "TikTok"
	case "kuaishou":
		return "快手"
	case "weibo":
		return "微博"
	}
	return key
}

// PendingAsk 对位 PendingAsk。
type PendingAsk struct {
	Kind    string          `json:"kind"`
	Replay  string          `json:"replay"`
	Choices []AccountChoice `json:"choices"`
}

// ChatKey 对位 ChatKey：缺 integration/chat 任一 = 无状态模式（不记上下文、绝不报错）。
type ChatKey struct {
	WorkspaceID, IntegrationID, ChatID string
}

func (k ChatKey) valid() bool { return k.IntegrationID != "" && k.ChatID != "" }
func (k ChatKey) id() string  { return k.IntegrationID + "|" + k.ChatID }

// ConversationState 对位 ConversationState（"" = 未绑定/未选）。
type ConversationState struct {
	AccountID       string
	AgentTemplateID string
	Turns           []BotTurn
	Pending         *PendingAsk
}

// TrimTurns 对位 trimTurns：过滤非法、留最近 8、每条截 800（rune 近似 UTF-16）。
func TrimTurns(turns []BotTurn) []BotTurn {
	out := []BotTurn{}
	for _, t := range turns {
		if t.Role != "user" && t.Role != "assistant" {
			continue
		}
		if strings.TrimSpace(t.Content) == "" {
			continue
		}
		r := []rune(t.Content)
		if len(r) > MaxTurnChars {
			r = r[:MaxTurnChars]
		}
		out = append(out, BotTurn{Role: t.Role, Content: string(r)})
	}
	if len(out) > MaxTurns {
		out = out[len(out)-MaxTurns:]
	}
	return out
}

// ConversationStore 会话存储面。
type ConversationStore interface {
	Load(k ChatKey, now time.Time) ConversationState
	SetPending(k ChatKey, ask PendingAsk, now time.Time) bool
	ClearPending(k ChatKey)
	AppendTurns(k ChatKey, add, prev []BotTurn, now time.Time)
	BindAccount(k ChatKey, accountID string) bool
	BindAgent(k ChatKey, agentTemplateID string) bool
	Reset(k ChatKey)
	Touch(k ChatKey, chatType string)
}

// MemoryConversationStore 内存实现（契约测试与单机形态）。
type MemoryConversationStore struct {
	mu sync.Mutex
	m  map[string]*convRow
}

type convRow struct {
	workspaceID, accountID, agentTemplateID string
	turns                                   []BotTurn
	turnsAt                                 time.Time
	pending                                 *PendingAsk
	pendingAt                               time.Time
	chatType                                string
	msgCount                                int
}

func NewMemoryConversationStore() *MemoryConversationStore {
	return &MemoryConversationStore{m: map[string]*convRow{}}
}

func (s *MemoryConversationStore) row(k ChatKey, create bool) *convRow {
	r, ok := s.m[k.id()]
	if !ok && create {
		r = &convRow{workspaceID: k.WorkspaceID}
		s.m[k.id()] = r
	}
	return r
}

func (s *MemoryConversationStore) Load(k ChatKey, now time.Time) ConversationState {
	if !k.valid() {
		return ConversationState{Turns: []BotTurn{}}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	r := s.row(k, false)
	if r == nil {
		return ConversationState{Turns: []BotTurn{}}
	}
	st := ConversationState{AccountID: r.accountID, AgentTemplateID: r.agentTemplateID, Turns: []BotTurn{}}
	if now.Sub(r.turnsAt) < BotChatTTLMS*time.Millisecond {
		st.Turns = TrimTurns(append([]BotTurn{}, r.turns...))
	}
	if r.pending != nil && now.Sub(r.pendingAt) < PendingTTLMS*time.Millisecond {
		p := *r.pending
		st.Pending = &p
	}
	return st
}

// SetPending 存不下回 false——调用方据此不许在文案里承诺「直接回我账号名」。
func (s *MemoryConversationStore) SetPending(k ChatKey, ask PendingAsk, now time.Time) bool {
	if !k.valid() || ask.Replay == "" || len([]rune(ask.Replay)) > PendingReplayMax || len(ask.Choices) == 0 {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	r := s.row(k, true)
	p := ask
	r.pending = &p
	r.pendingAt = now
	return true
}

func (s *MemoryConversationStore) ClearPending(k ChatKey) {
	if !k.valid() {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if r := s.row(k, false); r != nil {
		r.pending = nil
	}
}

func (s *MemoryConversationStore) AppendTurns(k ChatKey, add, prev []BotTurn, now time.Time) {
	if !k.valid() {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	r := s.row(k, true)
	r.turns = TrimTurns(append(append([]BotTurn{}, prev...), add...))
	r.turnsAt = now
}

func (s *MemoryConversationStore) BindAccount(k ChatKey, accountID string) bool {
	if !k.valid() {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.row(k, true).accountID = accountID
	return true
}

func (s *MemoryConversationStore) BindAgent(k ChatKey, agentTemplateID string) bool {
	if !k.valid() {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.row(k, true).agentTemplateID = agentTemplateID
	return true
}

// Reset 清上下文与待答槽，账号绑定保留（与 TS 一致）。
func (s *MemoryConversationStore) Reset(k ChatKey) {
	if !k.valid() {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if r := s.row(k, false); r != nil {
		r.turns = []BotTurn{}
		r.turnsAt = time.Time{}
		r.pending = nil
	}
}

func (s *MemoryConversationStore) Touch(k ChatKey, chatType string) {
	if !k.valid() {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	r := s.row(k, true)
	if chatType != "" {
		r.chatType = chatType
	}
	r.msgCount++
}

var (
	answerPrefixRe = regexp.MustCompile(`^(?:那?就?)?(?:用|选|切到|切换到|换成|是|要)?\s*(?:账号)?\s*[「『"“]?`)
	answerSuffixRe = regexp.MustCompile(`[」』"”]?\s*(?:这个|那个)?\s*(?:账号|号)?\s*(?:吧|呗|了|啊|谢谢)?[。.!！~\s]*$`)
	slashAccountRe = regexp.MustCompile(`^/(账号|分析|体检)(?:\s|$)`)
)

// MatchAccountAnswer 对位 matchAccountAnswer：只认「去掉客套就剩账号名」的全等
// 匹配（先原话、再剥壳），包含匹配一概不认（判错代价不对称，理由见 TS 注释）。
func MatchAccountAnswer(choices []AccountChoice, text string) *AccountChoice {
	raw := strings.TrimSpace(text)
	if raw == "" || len([]rune(raw)) > 40 {
		return nil
	}
	body := raw
	if loc := slashAccountRe.FindStringIndex(body); loc != nil {
		body = strings.TrimSpace(body[loc[1]:])
	}
	stripped := strings.TrimSpace(answerSuffixRe.ReplaceAllString(answerPrefixRe.ReplaceAllString(body, ""), ""))
	for _, form := range []string{body, stripped} {
		if form == "" {
			continue
		}
		var hit *AccountChoice
		n := 0
		for i := range choices {
			if strings.EqualFold(choices[i].Name, form) {
				hit = &choices[i]
				n++
			}
		}
		if n == 1 {
			return hit
		}
	}
	return nil
}

// QuoteSaid 对位 quoteSaid（引用原话上限 24 字）。
func QuoteSaid(text string) string {
	t := strings.Join(strings.Fields(text), " ")
	r := []rune(t)
	if len(r) > 24 {
		return string(r[:24]) + "…"
	}
	return t
}

// ResolveAccount 对位 resolveAccount 的纯判定（choices 非空回填口径同 TS）。
type AccountResolution struct {
	OK      bool
	Account *AccountChoice
	Source  string // named | bound | only
	Message string
	Choices []AccountChoice
}

func ResolveAccount(accounts []AccountChoice, name, boundID string) AccountResolution {
	if len(accounts) == 0 {
		return AccountResolution{Message: "这个工作区还没有创作者账号。先去烽火台建一个账号，机器人才知道该把事情记到谁名下。"}
	}
	name = strings.TrimSpace(name)
	if name != "" {
		var exact []AccountChoice
		for _, a := range accounts {
			if a.Name == name {
				exact = append(exact, a)
			}
		}
		fuzzy := exact
		if len(fuzzy) == 0 {
			for _, a := range accounts {
				if strings.Contains(a.Name, name) || strings.Contains(name, a.Name) {
					fuzzy = append(fuzzy, a)
				}
			}
		}
		if len(fuzzy) == 1 {
			return AccountResolution{OK: true, Account: &fuzzy[0], Source: "named"}
		}
		if len(fuzzy) > 1 {
			return AccountResolution{Message: "「" + name + "」匹配到多个账号：" + joinLines(fuzzy) + "。请写全名。", Choices: fuzzy}
		}
		return AccountResolution{Message: "没找到叫「" + name + "」的账号。当前可选：" + joinLines(accounts), Choices: accounts}
	}
	if boundID != "" {
		for i := range accounts {
			if accounts[i].ID == boundID {
				return AccountResolution{OK: true, Account: &accounts[i], Source: "bound"}
			}
		}
	}
	if len(accounts) == 1 {
		return AccountResolution{OK: true, Account: &accounts[0], Source: "only"}
	}
	msg := "这个工作区有 " + itoa(len(accounts)) + " 个账号：" + joinLines(accounts) + "。\n我不替你猜是哪个——发「/账号 名字」把本群固定到一个账号。"
	return AccountResolution{Message: msg, Choices: accounts}
}

func joinLines(list []AccountChoice) string {
	parts := make([]string, len(list))
	for i, a := range list {
		parts[i] = AccountLine(a)
	}
	return strings.Join(parts, "、")
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	b := []byte{}
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	return string(b)
}
