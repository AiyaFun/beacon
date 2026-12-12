package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"iyunci.cn/beacon/internal/ilink"
	"iyunci.cn/beacon/internal/secrets"
	"iyunci.cn/beacon/internal/store"
)

type fakeIlink struct {
	mu       sync.Mutex
	mode     string // normal | expired
	bufs     []string
	sent     []map[string]any
	sentText []string
}

func (f *fakeIlink) handler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	f.mu.Lock()
	defer f.mu.Unlock()
	switch {
	case strings.HasSuffix(r.URL.Path, "/ilink/bot/getupdates"):
		var body struct {
			Buf string `json:"get_updates_buf"`
		}
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &body)
		f.bufs = append(f.bufs, body.Buf)
		if f.mode == "expired" {
			_, _ = w.Write([]byte(`{"ret":-14,"errmsg":"session expired"}`))
			return
		}
		if body.Buf == "" {
			_, _ = w.Write([]byte(`{"ret":0,"get_updates_buf":"cur2","msgs":[
				{"message_id":1,"message_type":2,"from_user_id":"user1","context_token":"ctx-self","item_list":[{"type":1,"text_item":{"text":"自己的回执"}}]},
				{"message_id":2,"message_type":1,"from_user_id":"user1","context_token":"ctx-a","item_list":[{"type":1,"text_item":{"text":"/帮助"}}]},
				{"message_id":3,"message_type":1,"from_user_id":"stranger","context_token":"ctx-b","item_list":[{"type":1,"text_item":{"text":"在吗"}}]}
			]}`))
			return
		}
		_, _ = w.Write([]byte(`{"ret":0,"get_updates_buf":"cur2","msgs":[]}`))
	case strings.HasSuffix(r.URL.Path, "/ilink/bot/sendmessage"):
		var body struct {
			Msg struct {
				ToUserID     string `json:"to_user_id"`
				ContextToken string `json:"context_token"`
				ItemList     []struct {
					TextItem struct {
						Text string `json:"text"`
					} `json:"text_item"`
				} `json:"item_list"`
			} `json:"msg"`
		}
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &body)
		f.sent = append(f.sent, map[string]any{"to": body.Msg.ToUserID, "ctx": body.Msg.ContextToken})
		if len(body.Msg.ItemList) > 0 {
			f.sentText = append(f.sentText, body.Msg.ItemList[0].TextItem.Text)
		}
		_, _ = w.Write([]byte(`{"ret":0}`))
	default:
		w.WriteHeader(404)
	}
}

func seedIlinkBot(t *testing.T, a *App, mem *store.Memory, id string) {
	t.Helper()
	enc, err := secrets.Encrypt(`{"ilinkBotToken":"tok-fake","ilinkUserId":"user1","ilinkCursor":"","ilinkExpired":false}`, a.Cfg.MasterKey, a.Cfg.IsProd())
	if err != nil {
		t.Fatalf("encrypt: %v", err)
	}
	mem.BotIntegrations = append(mem.BotIntegrations, store.BotRec{
		ID: id, WorkspaceID: "ws1", Provider: "wechat", Label: "微信", Enabled: true,
		SecretsEnc: enc, AllowCommands: "[]", PushEvents: "[]", PushSchedule: "09:00",
	})
}

// 轮19 第1项：poller 合成全链（收信→游标先落库→去重→入站回复→只答不推），假服务器不真连 iLink。
func TestIlinkPollerSynthetic(t *testing.T) {
	f := &fakeIlink{mode: "normal"}
	srv := httptest.NewServer(http.HandlerFunc(f.handler))
	defer srv.Close()
	old := ilinkClientFor
	ilinkClientFor = func(base string) *ilink.Client { return &ilink.Client{Base: srv.URL, HTTP: srv.Client()} }
	defer func() { ilinkClientFor = old }()

	a, mem := testApp(t)
	seedIlinkBot(t, a, mem, "bot-wx-1")
	p := a.newIlinkPoller()
	ctx := context.Background()

	// 第一轮：3 条消息（自发回执跳过、绑定号走入站、陌生号固定回复）
	cont, failed := p.pollOnce(ctx, "bot-wx-1")
	if !cont || failed {
		t.Fatalf("pollOnce: cont=%v failed=%v", cont, failed)
	}
	f.mu.Lock()
	if len(f.sent) != 2 {
		t.Fatalf("应发 2 条回复（回执跳过），得 %d: %v", len(f.sent), f.sentText)
	}
	joined := strings.Join(f.sentText, "\n")
	if !strings.Contains(joined, "只服务绑定它的那个微信号") {
		t.Fatalf("陌生号口径: %s", joined)
	}
	if f.sent[0]["ctx"] != "ctx-a" || f.sent[1]["ctx"] != "ctx-b" {
		t.Fatalf("回复须挂入站 context_token: %v", f.sent)
	}
	f.mu.Unlock()
	// 游标已推进到 cur2（先落库）
	row, _ := mem.IlinkBotByID(ctx, "bot-wx-1")
	secs := a.readBotSecretsMap(row.SecretsEnc)
	if secs["ilinkCursor"] != "cur2" || secs["ilinkContextToken"] != "ctx-b" {
		t.Fatalf("游标/context 落库: %v", secs)
	}
	if mem.IlinkMeta["bot-wx-1"] == nil || mem.IlinkMeta["bot-wx-1"].LastOutboundAt == nil {
		t.Fatalf("最近发出应记录")
	}
	// 第二轮：带 cur2 去拉（服务端不再重发旧消息）→ 不再回复（去重靠游标）
	cont, _ = p.pollOnce(ctx, "bot-wx-1")
	if !cont {
		t.Fatalf("第二轮应继续")
	}
	f.mu.Lock()
	if len(f.bufs) != 2 || f.bufs[1] != "cur2" {
		t.Fatalf("第二轮应带 cur2: %v", f.bufs)
	}
	if len(f.sent) != 2 {
		t.Fatalf("旧消息不应重处理，得 %d 条发送", len(f.sent))
	}
	f.mu.Unlock()

	// 过期：ret=-14 → 标过期停循环、清游标
	f.mu.Lock()
	f.mode = "expired"
	f.mu.Unlock()
	cont, _ = p.pollOnce(ctx, "bot-wx-1")
	if cont {
		t.Fatalf("过期应停循环")
	}
	row, _ = mem.IlinkBotByID(ctx, "bot-wx-1")
	secs = a.readBotSecretsMap(row.SecretsEnc)
	if secs["ilinkExpired"] != true || secs["ilinkCursor"] != "" {
		t.Fatalf("过期口径: %v", secs)
	}
	if mem.IlinkMeta["bot-wx-1"].LastError == nil || !strings.Contains(*mem.IlinkMeta["bot-wx-1"].LastError, "重新扫码") {
		t.Fatalf("过期 lastError: %+v", mem.IlinkMeta["bot-wx-1"])
	}
	// 对账：过期机器人不起循环；停用也不起
	if n := p.reconcile(ctx); n != 0 {
		t.Fatalf("过期后对账应 0 循环，得 %d", n)
	}
}
