package api

// 微信 iLink 收信监督者 Go 版（轮19，对位 lib/bot/wechat-ilink-poller.ts）。
//
// 【防双跑铁律】get_updates_buf 是消费性游标，两处同时拉同一个 token 会互相吞消息。
// 本监督者默认关：只在 go-worker 进程且 BEACON_GO_WORKER_ENABLED=1（调度总闸）与
// BEACON_ILINK_POLLER_ENABLED=1（本监督者独立闸）同时满足时才启动；与 Next 侧监督者
// （worker.ts / 整机版 web 进程 instrumentation）绝不同开。切换步骤见 docs 第二十三节末：
// 先停 Next 侧监督者，再开 Go 侧环境变量重启 go-worker，回滚反之。
// 口径与 TS 一致：每 30 秒对账（新绑起、停用/删除/过期收）；循环内每轮现读库；
// 游标先落库再处理（宁漏答不重放）；message_type=2 自发回执跳过；只答不推；
// ret=-14 标过期停循环不重试；失败退避 2s 起翻倍封顶 60s；空回过快时补睡到 1 秒防热循环。

import (
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"sync"
	"time"

	"iyunci.cn/beacon/internal/bot"
	"iyunci.cn/beacon/internal/ilink"
	"iyunci.cn/beacon/internal/secrets"
	"iyunci.cn/beacon/internal/store"
)

// ilinkClientFor 协议客户端工厂（测试可替换为假服务器）；base 优先 secrets 里的 ilinkBaseUrl。
var ilinkClientFor = func(base string) *ilink.Client {
	return &ilink.Client{Base: base}
}

// ilinkPollerEnabled 独立闸：仅显式 =1。
func ilinkPollerEnabled(v string) bool { return v == "1" }

type ilinkLoopEntry struct {
	cancel context.CancelFunc
}

type ilinkPoller struct {
	a     *App
	mu    sync.Mutex
	loops map[string]*ilinkLoopEntry
	log   *slog.Logger
	sleep func(ctx context.Context, d time.Duration) bool // false = ctx 已取消
}

func (a *App) newIlinkPoller() *ilinkPoller {
	return &ilinkPoller{
		a: a, loops: map[string]*ilinkLoopEntry{}, log: a.Log,
		sleep: func(ctx context.Context, d time.Duration) bool {
			t := time.NewTimer(d)
			defer t.Stop()
			select {
			case <-ctx.Done():
				return false
			case <-t.C:
				return true
			}
		},
	}
}

func (p *ilinkPoller) store() (store.IlinkPollStore, bool) {
	ss, ok := p.a.Store.(store.IlinkPollStore)
	return ss, ok
}

// reconcile 对一遍库：该跑的起、不该跑的停（对位 reconcileIlinkLoops）。返回在跑循环数。
func (p *ilinkPoller) reconcile(ctx context.Context) int {
	ss, ok := p.store()
	if !ok {
		return 0
	}
	rows, err := ss.IlinkBots(ctx)
	if err != nil {
		return p.running()
	}
	want := map[string]bool{}
	for _, r := range rows {
		secs := p.a.readBotSecretsMap(r.SecretsEnc)
		tok, _ := secs["ilinkBotToken"].(string)
		exp, _ := secs["ilinkExpired"].(bool)
		if tok != "" && !exp {
			want[r.ID] = true
		}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	for id, entry := range p.loops {
		if !want[id] {
			entry.cancel()
			delete(p.loops, id)
		}
	}
	for id := range want {
		if _, has := p.loops[id]; has {
			continue
		}
		lctx, cancel := context.WithCancel(ctx)
		entry := &ilinkLoopEntry{cancel: cancel}
		p.loops[id] = entry
		go func(id string, entry *ilinkLoopEntry) {
			p.runLoop(lctx, id)
			p.mu.Lock()
			if p.loops[id] == entry {
				delete(p.loops, id)
			}
			p.mu.Unlock()
		}(id, entry)
	}
	return len(p.loops)
}

func (p *ilinkPoller) running() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.loops)
}

// StartIlinkSupervisor 启动监督者（30 秒对账）。只许在 worker 进程调用，且必须已过双闸。
func (a *App) StartIlinkSupervisor(ctx context.Context) {
	p := a.newIlinkPoller()
	go func() {
		p.reconcile(ctx)
		t := time.NewTicker(30 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				p.mu.Lock()
				for _, entry := range p.loops {
					entry.cancel()
				}
				p.loops = map[string]*ilinkLoopEntry{}
				p.mu.Unlock()
				return
			case <-t.C:
				p.reconcile(ctx)
			}
		}
	}()
	if a.Log != nil {
		a.Log.Info("微信 iLink 收信监督者（Go）已启动")
	}
}

// runLoop 单机器人常驻循环（对位 runLoop）。pollOnce 返回 false 表示应退出（停用/过期/凭据没了）。
func (p *ilinkPoller) runLoop(ctx context.Context, id string) {
	backoff := 2 * time.Second
	for {
		if ctx.Err() != nil {
			return
		}
		cont, failed := p.pollOnce(ctx, id)
		if !cont {
			return
		}
		if failed {
			if !p.sleep(ctx, backoff) {
				return
			}
			backoff *= 2
			if backoff > 60*time.Second {
				backoff = 60 * time.Second
			}
		} else {
			backoff = 2 * time.Second
		}
	}
}

// pollOnce 单轮：现读 → 长轮询 → 游标先落库 → 逐条处理。
// 返回 (继续循环, 本轮是否失败需退避)。
func (p *ilinkPoller) pollOnce(ctx context.Context, id string) (bool, bool) {
	ss, ok := p.store()
	if !ok {
		return false, false
	}
	row, err := ss.IlinkBotByID(ctx, id)
	if err != nil || row == nil || !row.Enabled {
		return false, false
	}
	secs := p.a.readBotSecretsMap(row.SecretsEnc)
	tok, _ := secs["ilinkBotToken"].(string)
	exp, _ := secs["ilinkExpired"].(bool)
	if tok == "" || exp {
		return false, false
	}
	base, _ := secs["ilinkBaseUrl"].(string)
	if base == "" {
		base = ilink.DefaultBase
	}
	cursor, _ := secs["ilinkCursor"].(string)
	started := time.Now()
	res := ilinkClientFor(base).GetUpdates(ctx, tok, cursor)
	if ctx.Err() != nil {
		return false, false
	}
	if !res.OK {
		if res.Expired {
			// 登录态过期：标过期 + 清游标 + 停。重试只会一直 -14，等用户重新扫码。
			secs["ilinkExpired"] = true
			secs["ilinkCursor"] = ""
			enc, eerr := p.encryptSecrets(secs)
			if eerr == nil {
				msg := "微信登录态已过期，请到「设置」重新扫码"
				_ = ss.IlinkStateUpdate(ctx, id, enc, &msg, false, false)
			}
			if p.log != nil {
				p.log.Warn("微信 iLink 登录态过期", "integrationId", id)
			}
			return false, false
		}
		enc, eerr := p.encryptSecrets(secs)
		if eerr == nil {
			msg := truncRunes("收信失败："+res.ErrMsg, 300)
			_ = ss.IlinkStateUpdate(ctx, id, enc, &msg, false, false)
		}
		return true, true
	}
	// 服务端 hold 35 秒才回空是常态；立刻回空别打成热循环
	if len(res.Msgs) == 0 {
		if el := time.Since(started); el < time.Second {
			if !p.sleep(ctx, time.Second-el) {
				return false, false
			}
		}
	}
	// 游标先落库再处理：处理途中崩了宁可漏答一条，不可重放旧消息（即去重口径）。
	next := cloneSecrets(secs)
	if res.Cursor != "" {
		next["ilinkCursor"] = res.Cursor
	}
	if cur, _ := next["ilinkCursor"].(string); cur != cursor {
		if enc, eerr := p.encryptSecrets(next); eerr == nil {
			_ = ss.IlinkStateUpdate(ctx, id, enc, nil, false, false)
		}
	}
	for _, m := range res.Msgs {
		if ctx.Err() != nil {
			return false, false
		}
		p.handleOne(ctx, row, next, base, tok, m)
	}
	return true, false
}

func cloneSecrets(m map[string]any) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

func (p *ilinkPoller) encryptSecrets(m map[string]any) (string, error) {
	b, _ := json.Marshal(m)
	return secrets.Encrypt(string(b), p.a.Cfg.MasterKey, p.a.Cfg.IsProd())
}

// handleOne 对位 handleOne：自发回执跳过、绑定号之外不服务、文字走入站管道、只答不推。
func (p *ilinkPoller) handleOne(ctx context.Context, row *store.IlinkBotRow, secs map[string]any, base, tok string, m ilink.Msg) {
	ss, _ := p.store()
	if m.MessageType == 2 {
		return
	}
	from := m.FromUserID
	if from == "" || m.ContextToken == "" {
		return
	}
	// 记下最近 context_token 并记最近收信（派活回执要挂 context）。
	secs["ilinkContextToken"] = m.ContextToken
	if enc, err := p.encryptSecrets(secs); err == nil && ss != nil {
		_ = ss.IlinkStateUpdate(ctx, row.ID, enc, nil, true, false)
	}
	var reply string
	boundUser, _ := secs["ilinkUserId"].(string)
	if boundUser != "" && from != boundUser {
		reply = "这个机器人只服务绑定它的那个微信号。"
	} else if text := ilink.TextOf(m); text != "" {
		integ := &bot.Integration{ID: row.ID, WorkspaceID: row.WorkspaceID, Provider: "wechat", Enabled: true}
		if row.AgentTemplateID != nil {
			integ.AgentTemplateID = *row.AgentTemplateID
		}
		var allow []string
		_ = json.Unmarshal([]byte(row.AllowCommands), &allow)
		integ.AllowCommands = bot.SanitizeAllowCommands(allow)
		out, err := p.a.botServiceFor(integ).Handle(ctx, row.WorkspaceID, text, bot.InboundContext{
			Provider: "wechat", IntegrationID: row.ID, ChatID: from, SenderID: from, IsGroup: false, GroupKnown: true,
		})
		if err != nil {
			// 入站引擎未就位/失败：不假装回复（同 TS handleOne 抛错时不发），记一笔待查。
			if p.log != nil {
				p.log.Warn("微信 iLink 单条处理失败", "integrationId", row.ID, "err", err)
			}
			return
		}
		reply = out
	} else {
		reply = "目前只能看懂文字消息，图片、语音、文件请转成文字再发我。"
	}
	if strings.TrimSpace(reply) == "" {
		return
	}
	if _, err := ilinkClientFor(base).SendText(ctx, tok, from, m.ContextToken, reply); err != nil {
		if p.log != nil {
			p.log.Warn("微信 iLink 回复失败", "integrationId", row.ID, "err", err)
		}
		if ss != nil {
			if enc, eerr := p.encryptSecrets(secs); eerr == nil {
				msg := truncRunes("回复失败："+err.Error(), 300)
				_ = ss.IlinkStateUpdate(ctx, row.ID, enc, &msg, false, false)
			}
		}
		return
	}
	if ss != nil {
		if enc, err := p.encryptSecrets(secs); err == nil {
			empty := ""
			_ = ss.IlinkStateUpdate(ctx, row.ID, enc, &empty, false, true)
		}
	}
}
