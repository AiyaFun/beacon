package bot

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func TestSupervisorBackoffAndAuthSlow(t *testing.T) {
	var sleeps []time.Duration
	sup := &Supervisor{IsAuth: IsAuthErr, Sleep: func(_ context.Context, d time.Duration) error { sleeps = append(sleeps, d); return nil }}
	ctx, cancel := context.WithCancel(context.Background())
	calls := 0
	_ = sup.Run(ctx, func(context.Context) error {
		calls++
		if calls == 1 {
			return &authErr{"x"}
		}
		if calls >= 3 {
			cancel()
			return context.Canceled
		}
		return context.DeadlineExceeded
	})
	if len(sleeps) < 2 || sleeps[0] != 5*time.Minute {
		t.Fatalf("鉴权应慢重试5m, sleeps=%v", sleeps)
	}
}

func TestFeishuTextParseAndDedupLogic(t *testing.T) {
	if got := parseFeishuText(`{"text":"你好"}`); got != "你好" {
		t.Fatalf("parse=%q", got)
	}
	d := NewMemoryDeduper()
	if !d.Seen(context.Background(), "feishu:i1:m1") {
		t.Fatal("首次应 fresh")
	}
	if d.Seen(context.Background(), "feishu:i1:m1") {
		t.Fatal("重复应 seen")
	}
}

func TestWecomAibotFakeServer(t *testing.T) {
	up := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	var gotSub atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := up.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer c.Close()
		var fr wecomFrame
		if err := c.ReadJSON(&fr); err != nil {
			return
		}
		if fr.Cmd == "aibot_subscribe" {
			gotSub.Store(true)
		}
		msg := wecomFrame{Cmd: "aibot_msg_callback"}
		msg.Headers.ReqID = "req-9"
		msg.Body = map[string]any{"msgid": "m1", "chatid": "chat1", "from_userid": "u1", "text": map[string]any{"content": "你好"}}
		_ = c.WriteJSON(msg)
		_ = c.WriteJSON(msg) // 重复一条验去重
		// 读回复
		_ = c.SetReadDeadline(time.Now().Add(3 * time.Second))
		var rep wecomFrame
		if err := c.ReadJSON(&rep); err == nil {
			if rep.Cmd != "aibot_respond_msg" || rep.Headers.ReqID != "req-9" {
				t.Errorf("回复应复用 req_id, got %+v", rep)
			}
		}
		time.Sleep(50 * time.Millisecond)
	}))
	defer srv.Close()
	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http")
	var handled atomic.Int32
	wc := &WecomAibotWS{IntegrationID: "i1", BotID: "b", Secret: "s", URL: wsURL, Deduper: NewMemoryDeduper()}
	wc.Handler = func(ctx context.Context, platform, integrationID, chatID, senderID, text, msgID, reqID string) error {
		handled.Add(1)
		if reqID != "req-9" {
			t.Errorf("reqID 应透传, got %q", reqID)
		}
		return wc.ReplyStream(chatID, reqID, "收到")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	_ = wc.ConnectOnce(ctx)
	if !gotSub.Load() {
		t.Fatal("应发 subscribe")
	}
	if handled.Load() != 1 {
		t.Fatalf("去重后应只处理1次, got %d", handled.Load())
	}
}

func TestDingtalkStreamFake(t *testing.T) {
	orig := dingtalkOpenGateway
	defer func() { dingtalkOpenGateway = orig }()
	dingtalkOpenGateway = func(context.Context, string, string, string) (string, string, error) { return "ws://fake", "tick", nil }
	up := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := up.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer c.Close()
		_ = c.WriteJSON(map[string]any{"specVersion": "1.0", "type": "SYSTEM", "headers": map[string]string{"topic": "ping", "messageId": "p1"}, "data": "{}"})
		_ = c.SetReadDeadline(time.Now().Add(3 * time.Second))
		var ack map[string]any
		if err := c.ReadJSON(&ack); err != nil {
			return
		}
		_ = c.WriteJSON(map[string]any{"specVersion": "1.0", "type": "CALLBACK", "headers": map[string]string{"messageId": "cb1"}, "data": `{"conversationId":"c1","senderStaffId":"s1","text":"hi"}`})
		_ = c.ReadJSON(&ack)
		time.Sleep(50 * time.Millisecond)
	}))
	defer srv.Close()
	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http")
	var handled atomic.Int32
	ds := &DingtalkStream{IntegrationID: "i1", ClientID: "a", ClientSecret: "b", Deduper: NewMemoryDeduper(),
		Dial: func(url string) (*websocket.Conn, error) {
			if !strings.Contains(url, "ticket=tick") {
				t.Errorf("应带 ticket: %s", url)
			}
			c, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
			return c, err
		}}
	ds.Handler = func(context.Context, string, string, string, string, string, string, string) error {
		handled.Add(1)
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	_ = ds.ConnectOnce(ctx)
	if handled.Load() != 1 {
		t.Fatalf("钉钉应处理1条, got %d", handled.Load())
	}
}

func TestDingtalkOpenGatewayRealFakeHTTP(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"endpoint":"wss://x","ticket":"t1"}`))
	}))
	defer srv.Close()
	ep, tk, err := dingtalkOpenGatewayReal(context.Background(), "id", "sec", srv.URL)
	if err != nil || ep != "wss://x" || tk != "t1" {
		t.Fatalf("open gateway: %v %q %q", err, ep, tk)
	}
}
