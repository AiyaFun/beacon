package bot

// 批5 三平台长连接（对照 TS 侧二号只读梳理 + 官方协议）：
// - 飞书：仅整机版走 WS，官方 SDK（larkws）自重连；TS 的 WS 路漏了去重，Go 补上：message_id 先过
//   Deduper（可落库实现）才进 handler，防重推重复回复。
// - 企微 aibot：wss://openws.work.weixin.qq.com，JSON 帧 cmd/headers.req_id/body，心跳 30s、
//   pendingPings>=2 未回则断开重连，subscribe=aibot_subscribe(bot_id/secret)，回复必须复用入站 req_id
//   且 9.5 分钟内 finish，去重键 wecom_aibot:+msgid，只答不推，openStreams 以 (integrationId,chatId) 存续，
//   监督退避 2s 起翻倍上限 60s、鉴权失败 5 分钟慢重试。
// - 钉钉：TS 侧没有 Stream 长连接（只有 webhook），Go 按官方 Stream 协议新研：
//   POST /v1.0/gateway/connections/open 取 endpoint+ticket 后建 WS，system ping 回 pong，EVENT 帧回 ACK。
// 全部客户端默认不启用：组装方（cmd/connector）配置闸门开启后才 Start，无测试应用时不连真平台。

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
	"github.com/larksuite/oapi-sdk-go/v3/event/dispatcher"
	larkim "github.com/larksuite/oapi-sdk-go/v3/service/im/v1"
	larkws "github.com/larksuite/oapi-sdk-go/v3/ws"
)

// Deduper 消息去重：Seen 第一次见返回 true。生产可注入落库实现（AgentLedger seen），测试用内存。
type Deduper interface {
	Seen(ctx context.Context, key string) bool
}

// DeduperFunc 函数版去重器（connector 用 AgentLedger.MarkSeen 落库适配）。
type DeduperFunc func(ctx context.Context, key string) bool

func (f DeduperFunc) Seen(ctx context.Context, key string) bool { return f(ctx, key) }

// MemoryDeduper 进程内去重（复用 SeenSet 的 500 条有界口径）。
type MemoryDeduper struct{ set *SeenSet }

func NewMemoryDeduper() *MemoryDeduper { return &MemoryDeduper{set: NewSeenSet()} }

func (m *MemoryDeduper) Seen(_ context.Context, key string) bool {
	parts := strings.SplitN(key, ":", 2)
	if len(parts) == 2 {
		return m.set.MarkSeen(parts[0], parts[1])
	}
	return m.set.MarkSeen("ws", key)
}

// InboundHandler 长连接入站统一回调（已去重后才调）。
type InboundHandler func(ctx context.Context, platform, integrationID, chatID, senderID, text, msgID, reqID string) error

// Supervisor 断线重连监督：退避 2s 起、每次翻倍、上限 60s；鉴权失败慢重试 5 分钟。
type Supervisor struct {
	Name     string
	IsAuth   func(error) bool
	Sleep    func(ctx context.Context, d time.Duration) error
	Min, Max time.Duration
	AuthWait time.Duration
}

func (s *Supervisor) Run(ctx context.Context, connect func(ctx context.Context) error) error {
	backoff := s.Min
	if backoff <= 0 {
		backoff = 2 * time.Second
	}
	maxB := s.Max
	if maxB <= 0 {
		maxB = 60 * time.Second
	}
	authWait := s.AuthWait
	if authWait <= 0 {
		authWait = 5 * time.Minute
	}
	sleep := s.Sleep
	if sleep == nil {
		sleep = func(ctx context.Context, d time.Duration) error {
			t := time.NewTimer(d)
			defer t.Stop()
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-t.C:
				return nil
			}
		}
	}
	for {
		err := connect(ctx)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		wait := backoff
		if s.IsAuth != nil && err != nil && s.IsAuth(err) {
			wait = authWait
			backoff = s.Min
			if backoff <= 0 {
				backoff = 2 * time.Second
			}
		} else {
			backoff *= 2
			if backoff > maxB {
				backoff = maxB
			}
		}
		if err := sleep(ctx, wait); err != nil {
			return err
		}
	}
}

// ── 飞书 WS ──

type FeishuWS struct {
	AppID, AppSecret, IntegrationID string
	Deduper                         Deduper
	Handler                         InboundHandler
}

func (f *FeishuWS) Start(ctx context.Context) error {
	if f.AppID == "" || f.AppSecret == "" {
		return fmt.Errorf("feishu ws: appId/appSecret 未配置")
	}
	handler := dispatcher.NewEventDispatcher("", "").
		OnP2MessageReceiveV1(func(c context.Context, ev *larkim.P2MessageReceiveV1) error {
			if ev == nil || ev.Event == nil || ev.Event.Message == nil {
				return nil
			}
			msg := ev.Event.Message
			msgID := strPtr(msg.MessageId)
			// WS 路去重（补 TS 漏的这一环；key 带 message_id，落库实现可替换 Deduper）。
			if f.Deduper != nil && msgID != "" && !f.Deduper.Seen(c, "feishu:"+f.IntegrationID+":"+msgID) {
				return nil
			}
			text := parseFeishuText(strPtr(msg.Content))
			senderID := ""
			if ev.Event.Sender != nil && ev.Event.Sender.SenderId != nil {
				senderID = strPtr(ev.Event.Sender.SenderId.OpenId)
			}
			if f.Handler != nil {
				return f.Handler(c, "feishu", f.IntegrationID, strPtr(msg.ChatId), senderID, text, msgID, "")
			}
			return nil
		})
	cli := larkws.NewClient(f.AppID, f.AppSecret, larkws.WithEventHandler(handler))
	return cli.Start(ctx)
}

func strPtr(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func parseFeishuText(content string) string {
	var v struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal([]byte(content), &v); err == nil {
		return v.Text
	}
	return content
}

// ── 企微 aibot WS ──

const wecomAibotWSURL = "wss://openws.work.weixin.qq.com"

type wecomFrame struct {
	Cmd     string `json:"cmd"`
	Headers struct {
		ReqID string `json:"req_id"`
	} `json:"headers"`
	Body    map[string]any `json:"body"`
	ErrCode int            `json:"errcode,omitempty"`
	ErrMsg  string         `json:"errmsg,omitempty"`
}

type WecomAibotWS struct {
	BotID, Secret, IntegrationID string
	Deduper                      Deduper
	Handler                      InboundHandler
	URL                          string // 测试注入
	Dial                         func(url string) (*websocket.Conn, error)
	mu                           sync.Mutex
	writeMu                      sync.Mutex
	streams                      map[string]*websocket.Conn // (integrationId,chatId) -> conn
	pending                      int
}

func (w *WecomAibotWS) writeJSON(conn *websocket.Conn, v any) error {
	w.writeMu.Lock()
	defer w.writeMu.Unlock()
	return conn.WriteJSON(v)
}

func (w *WecomAibotWS) url() string {
	if w.URL != "" {
		return w.URL
	}
	return wecomAibotWSURL
}

// ReplyStream 在原连接上用入站 req_id 回复（aibot_respond_msg，finish=true）。只答不推：无 open stream 时明确报错。
func (w *WecomAibotWS) ReplyStream(chatID, reqID, text string) error {
	w.mu.Lock()
	conn := w.streams[w.IntegrationID+"\x00"+chatID]
	w.mu.Unlock()
	if conn == nil {
		return fmt.Errorf("wecom_aibot: 无 open stream（只答不推，需对方先发消息）")
	}
	frame := wecomFrame{Cmd: "aibot_respond_msg"}
	frame.Headers.ReqID = reqID
	frame.Body = map[string]any{"msgtype": "text", "text": map[string]any{"content": text}, "finish": true}
	return w.writeJSON(conn, frame)
}

func (w *WecomAibotWS) ConnectOnce(ctx context.Context) error {
	if w.BotID == "" || w.Secret == "" {
		return &authErr{"wecom_aibot: bot_id/secret 未配置"}
	}
	dial := w.Dial
	if dial == nil {
		dial = func(url string) (*websocket.Conn, error) {
			c, _, err := websocket.DefaultDialer.Dial(url, nil)
			return c, err
		}
	}
	conn, err := dial(w.url())
	if err != nil {
		return err
	}
	defer func() {
		_ = conn.Close()
		w.mu.Lock()
		for k, c := range w.streams {
			if c == conn {
				delete(w.streams, k)
			}
		}
		w.mu.Unlock()
	}()
	w.mu.Lock()
	if w.streams == nil {
		w.streams = map[string]*websocket.Conn{}
	}
	w.pending = 0
	w.mu.Unlock()
	// subscribe
	sub := wecomFrame{Cmd: "aibot_subscribe"}
	sub.Body = map[string]any{"bot_id": w.BotID, "secret": w.Secret}
	if err := w.writeJSON(conn, sub); err != nil {
		return err
	}
	// 心跳：30s ping，pending>=2 未回 pong 则断开（由 Supervisor 重连）；ctx 取消时关闭连接唤醒 ReadJSON。
	done := make(chan struct{})
	defer close(done)
	go func() {
		t := time.NewTicker(30 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-done:
				return
			case <-ctx.Done():
				_ = conn.Close()
				return
			case <-t.C:
				w.mu.Lock()
				w.pending++
				pend := w.pending
				w.mu.Unlock()
				if pend >= 2 {
					_ = conn.Close()
					return
				}
				_ = w.writeJSON(conn, wecomFrame{Cmd: "ping"})
			}
		}
	}()
	for {
		var fr wecomFrame
		if err := conn.ReadJSON(&fr); err != nil {
			return err
		}
		if fr.ErrCode == 40001 || fr.ErrCode == 41001 {
			return &authErr{fmt.Sprintf("wecom_aibot auth: %d %s", fr.ErrCode, fr.ErrMsg)}
		}
		switch fr.Cmd {
		case "pong", "aibot_pong":
			w.mu.Lock()
			w.pending = 0
			w.mu.Unlock()
		case "aibot_msg_callback", "aibot_callback":
			msgID := strOf(fr.Body, "msgid")
			chatID := strOf(fr.Body, "chatid")
			// 去重键 wecom_aibot:+msgid
			if w.Deduper != nil && msgID != "" && !w.Deduper.Seen(ctx, "wecom_aibot:"+msgID) {
				continue
			}
			w.mu.Lock()
			w.streams[w.IntegrationID+"\x00"+chatID] = conn
			w.mu.Unlock()
			// stream 保留 9.5 分钟有效窗由 ReplyStream 的调用时机保证（监督层在过期後回退 webhook 口径）。
			text := ""
			if tm, ok := fr.Body["text"].(map[string]any); ok {
				text = strOf(tm, "content")
			}
			if w.Handler != nil {
				_ = w.Handler(ctx, "wecom_aibot", w.IntegrationID, chatID, strOf(fr.Body, "from_userid"), text, msgID, fr.Headers.ReqID)
			}
		}
	}
}

type authErr struct{ msg string }

func (e *authErr) Error() string { return e.msg }

func IsAuthErr(err error) bool { _, ok := err.(*authErr); return ok }

// ── 钉钉 Stream（官方协议新研，TS 无参考） ──

type DingtalkStream struct {
	ClientID, ClientSecret, IntegrationID string
	Deduper                               Deduper
	Handler                               InboundHandler
	OpenURL                               string // 测试注入；空=https://api.dingtalk.com/v1.0/gateway/connections/open
	Dial                                  func(url string) (*websocket.Conn, error)
}

// OpenStream 取 endpoint+ticket（函数变量供测试注入 fake gateway）。
var dingtalkOpenGateway = func(ctx context.Context, clientID, clientSecret, openURL string) (string, string, error) {
	return dingtalkOpenGatewayReal(ctx, clientID, clientSecret, openURL)
}

func (d *DingtalkStream) ConnectOnce(ctx context.Context) error {
	if d.ClientID == "" || d.ClientSecret == "" {
		return &authErr{"dingtalk stream: clientId/clientSecret 未配置"}
	}
	endpoint, ticket, err := dingtalkOpenGateway(ctx, d.ClientID, d.ClientSecret, d.OpenURL)
	if err != nil {
		return err
	}
	dial := d.Dial
	if dial == nil {
		dial = func(url string) (*websocket.Conn, error) {
			c, _, err := websocket.DefaultDialer.Dial(url, nil)
			return c, err
		}
	}
	conn, err := dial(endpoint + "?ticket=" + ticket)
	if err != nil {
		return err
	}
	defer conn.Close()
	done := make(chan struct{})
	defer close(done)
	go func() {
		select {
		case <-done:
		case <-ctx.Done():
			_ = conn.Close()
		}
	}()
	for {
		var fr struct {
			SpecVersion string            `json:"specVersion"`
			Type        string            `json:"type"`
			Headers     map[string]string `json:"headers"`
			Data        string            `json:"data"`
		}
		if err := conn.ReadJSON(&fr); err != nil {
			return err
		}
		switch fr.Type {
		case "SYSTEM":
			if fr.Headers["topic"] == "ping" {
				// 回 pong：原样带回 messageId。
				_ = conn.WriteJSON(map[string]any{"code": 200, "headers": map[string]string{"contentType": "application/json", "messageId": fr.Headers["messageId"]}, "message": "OK", "data": fr.Data})
			}
		case "EVENT", "CALLBACK":
			var data map[string]any
			_ = json.Unmarshal([]byte(fr.Data), &data)
			msgID := fr.Headers["messageId"]
			if d.Deduper != nil && msgID != "" && !d.Deduper.Seen(ctx, "dingtalk:"+msgID) {
				continue
			}
			// ACK 先回，业务异步由 Handler 同步执行完再回也符合 Stream 的 at-least-once（去重兜底）。
			_ = conn.WriteJSON(map[string]any{"code": 200, "headers": map[string]string{"contentType": "application/json", "messageId": msgID}, "message": "OK", "data": "{\"response\":null}"})
			if d.Handler != nil {
				text := strOf(data, "text")
				if text == "" {
					if tObj, ok := data["text"].(map[string]any); ok {
						text = strOf(tObj, "content")
					}
				}
				_ = d.Handler(ctx, "dingtalk", d.IntegrationID, strOf(data, "conversationId"), strOf(data, "senderStaffId"), text, msgID, fr.Headers["messageId"])
			}
		}
	}
}
