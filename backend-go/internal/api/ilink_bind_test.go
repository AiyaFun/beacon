package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"iyunci.cn/beacon/internal/ilink"
	"iyunci.cn/beacon/internal/store"
)

// 轮18 第3项：iLink 扫码向导合成验证（假 iLink 服务器，不真扫码不真绑真实账号）。
func TestIlinkWizardSynthetic(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "/ilink/bot/get_bot_qrcode"):
			if r.Header.Get("AuthorizationType") != "ilink_bot_token" || r.Header.Get("X-WECHAT-UIN") == "" {
				t.Errorf("协议头缺失: %v", r.Header)
			}
			_, _ = w.Write([]byte(`{"qrcode":"qr1","qrcode_img_content":"https://qr.example/bind"}`))
		case strings.HasSuffix(r.URL.Path, "/ilink/bot/get_qrcode_status"):
			n := calls.Add(1)
			if n == 1 {
				_, _ = w.Write([]byte(`{"status":"wait"}`))
			} else if n == 2 {
				_, _ = w.Write([]byte(`{"status":"scaned"}`))
			} else {
				_, _ = w.Write([]byte(`{"status":"confirmed","bot_token":"tok-fake-secret","ilink_bot_id":"bot1","ilink_user_id":"user1","baseurl":"https://ilinkai.weixin.qq.com"}`))
			}
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	old := ilinkClientFn
	ilinkClientFn = func() *ilink.Client { return &ilink.Client{Base: srv.URL, HTTP: srv.Client()} }
	defer func() { ilinkClientFn = old }()

	a, mem := testApp(t)
	h := webSession(mem, "owner")
	// 拿码
	code, b := postJSON(a, h, "/api/app/settings/bots/ilink/qr", `{}`)
	if code != 200 || !strings.Contains(b, `"qrcode":"qr1"`) || !strings.Contains(b, "svg") {
		t.Fatalf("拿码: %d %s", code, b)
	}
	if strings.Contains(b, "tok-fake-secret") {
		t.Fatalf("token 不得出现在拿码响应")
	}
	// 状态轮询：wait → scaned → confirmed 落库
	if _, b := postJSON(a, h, "/api/app/settings/bots/ilink/status", `{"qrcode":"qr1"}`); !strings.Contains(b, `"status":"wait"`) {
		t.Fatalf("wait: %s", b)
	}
	if _, b := postJSON(a, h, "/api/app/settings/bots/ilink/status", `{"qrcode":"qr1"}`); !strings.Contains(b, `"status":"scaned"`) {
		t.Fatalf("scaned: %s", b)
	}
	code, b = postJSON(a, h, "/api/app/settings/bots/ilink/status", `{"qrcode":"qr1"}`)
	if code != 200 || !strings.Contains(b, `"status":"confirmed"`) || strings.Contains(b, "tok-fake-secret") {
		t.Fatalf("confirmed: %d %s", code, b)
	}
	bots, _ := mem.BotsListByWorkspace(nil, "ws1")
	var wx *store.BotRec
	for i := range bots {
		if bots[i].Provider == "wechat" {
			wx = &bots[i]
		}
	}
	if wx == nil || wx.InboundKey == nil || *wx.InboundKey != "wxilink_bot1" || !wx.Enabled {
		t.Fatalf("落库: %+v", wx)
	}
	secs := a.readBotSecretsMap(wx.SecretsEnc)
	if secs["ilinkBotToken"] != "tok-fake-secret" || secs["ilinkUserId"] != "user1" || secs["ilinkCursor"] != "" || secs["ilinkExpired"] != false {
		t.Fatalf("secrets 口径: %v", secs)
	}
	// 同号再扫 → 更新同一条不新增
	if _, b := postJSON(a, h, "/api/app/settings/bots/ilink/status", `{"qrcode":"qr1"}`); !strings.Contains(b, `"id":"`+wx.ID+`"`) {
		t.Fatalf("同号更新: %s", b)
	}
	bots2, _ := mem.BotsListByWorkspace(nil, "ws1")
	n := 0
	for _, x := range bots2 {
		if x.Provider == "wechat" {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("同号不应新增，得 %d", n)
	}
	// existingId 不存在 → 机器人不存在
	calls.Store(99)
	if _, b := postJSON(a, h, "/api/app/settings/bots/ilink/status", `{"qrcode":"qr1","existingId":"nope"}`); !strings.Contains(b, "机器人不存在") {
		t.Fatalf("existingId 闸: %s", b)
	}
	// viewer 无 byok.manage
	mem.Sessions["tokV"] = store.Session{MemberID: "m9", TenantID: "t1", WorkspaceID: "ws1", AccountID: "acc1", Role: "viewer"}
	hv := map[string]string{"Cookie": "beacon_session=tokV"}
	if code, _ := postJSON(a, hv, "/api/app/settings/bots/ilink/qr", `{}`); code == 200 {
		t.Fatalf("viewer 不应拿码")
	}
	// 旧口径兼容：无 qrcode 查绑定态
	if _, b := postJSON(a, h, "/api/app/settings/bots/ilink/status", `{"id":"`+wx.ID+`"}`); !strings.Contains(b, `"bound":true`) {
		t.Fatalf("绑定态兼容: %s", b)
	}
}
