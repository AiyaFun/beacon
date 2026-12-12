package bot

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// 三平台发送客户端：请求构造/错误映射全走 httptest fake，不真外呼。

func TestFeishuSendFlow(t *testing.T) {
	var gotPath, gotAuth, gotBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(r.URL.Path, "/tenant_access_token/internal") {
			_, _ = w.Write([]byte(`{"code":0,"tenant_access_token":"t-abc"}`))
			return
		}
		gotPath, gotAuth, gotBody = r.URL.Path+"?"+r.URL.RawQuery, r.Header.Get("Authorization"), string(b)
		_, _ = w.Write([]byte(`{"code":0,"data":{"message_id":"om_1"}}`))
	}))
	defer srv.Close()
	c := NewFeishuClient(srv.URL, srv.Client())
	tok, errText := c.TenantAccessToken(context.Background(), "cli_x", "sec")
	if errText != "" || tok != "t-abc" {
		t.Fatalf("token: %q %q", tok, errText)
	}
	res := c.ReplyText(context.Background(), tok, "oc_1", "你好")
	if !res.OK || res.MessageID != "om_1" {
		t.Fatalf("reply: %+v", res)
	}
	if !strings.Contains(gotPath, "/open-apis/im/v1/messages?receive_id_type=chat_id") || gotAuth != "Bearer t-abc" {
		t.Fatalf("请求构造: %s %s", gotPath, gotAuth)
	}
	var body map[string]any
	_ = json.Unmarshal([]byte(gotBody), &body)
	if body["receive_id"] != "oc_1" || body["msg_type"] != "text" {
		t.Fatalf("body: %s", gotBody)
	}
}

func TestFeishuTokenErrorMapping(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"code":10003,"msg":"invalid app_secret"}`))
	}))
	defer srv.Close()
	c := NewFeishuClient(srv.URL, srv.Client())
	_, errText := c.TenantAccessToken(context.Background(), "cli_x", "bad")
	if !strings.Contains(errText, "invalid app_secret") || !strings.Contains(errText, "10003") {
		t.Fatalf("错误映射: %q", errText)
	}
}

func TestDingtalkSendFlow(t *testing.T) {
	var gotPath, gotToken string
	mux := http.NewServeMux()
	mux.HandleFunc("/gettoken", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"errcode":0,"access_token":"dt-tok"}`))
	})
	mux.HandleFunc("/v1.0/robot/groupMessages/send", func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotToken = r.URL.Path, r.Header.Get("x-acs-dingtalk-access-token")
		_, _ = w.Write([]byte(`{"processQueryKey":"pk1"}`))
	})
	mux.HandleFunc("/v1.0/robot/oToMessages/batchSend", func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		_, _ = w.Write([]byte(`{"processQueryKey":"pk2"}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	c := NewDingtalkClient(srv.URL, srv.URL, srv.Client())
	tok, errText := c.AccessToken(context.Background(), "key", "sec")
	if errText != "" || tok != "dt-tok" {
		t.Fatalf("token: %q %q", tok, errText)
	}
	res := c.SendToConversation(context.Background(), tok, "robot1", "cidABC", "hi")
	if !res.OK || gotPath != "/v1.0/robot/groupMessages/send" || gotToken != "dt-tok" {
		t.Fatalf("群发: %+v path=%s", res, gotPath)
	}
	res = c.SendToConversation(context.Background(), tok, "robot1", "user9", "hi")
	if !res.OK || gotPath != "/v1.0/robot/oToMessages/batchSend" {
		t.Fatalf("单聊: %+v path=%s", res, gotPath)
	}
	if r := c.ReplyViaSession(context.Background(), "", "hi"); r.OK {
		t.Fatal("空 webhook 应失败")
	}
}

func TestWecomSendFlow(t *testing.T) {
	var gotQuery string
	mux := http.NewServeMux()
	mux.HandleFunc("/cgi-bin/gettoken", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"errcode":0,"access_token":"wc-tok"}`))
	})
	mux.HandleFunc("/cgi-bin/message/send", func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.RawQuery
		_, _ = w.Write([]byte(`{"errcode":0,"msgid":"m1"}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	c := NewWecomClient(srv.URL, srv.Client())
	tok, errText := c.AccessToken(context.Background(), "corp", "sec")
	if errText != "" || tok != "wc-tok" {
		t.Fatalf("token: %q %q", tok, errText)
	}
	res := c.SendAppText(context.Background(), tok, "1000002", "hello")
	if !res.OK || !strings.Contains(gotQuery, "access_token=wc-tok") {
		t.Fatalf("发送: %+v %s", res, gotQuery)
	}
}

func TestWebhookSigns(t *testing.T) {
	if FeishuWebhookSign(123, "s") == "" || DingtalkWebhookSignURL("https://hook", "s", 123) == "https://hook" {
		t.Fatal("签名为空")
	}
	if !strings.Contains(DingtalkWebhookSignURL("https://hook", "s", 123), "timestamp=123&sign=") {
		t.Fatal("钉钉签名 URL 构造不对")
	}
	// 同输入同输出（确定性）。
	if FeishuWebhookSign(42, "k") != FeishuWebhookSign(42, "k") {
		t.Fatal("飞书签名不确定")
	}
}

func TestPlatformSenderGating(t *testing.T) {
	s := &PlatformSender{}
	if err := s.Send(context.Background(), ChatKey{IntegrationID: "i1", ChatID: "c1"}, "x"); err != ErrSendNotMigrated {
		t.Fatalf("无凭据应 ErrSendNotMigrated: %v", err)
	}
	s2 := &PlatformSender{Lookup: func(context.Context, string) (SendCredentials, bool) { return SendCredentials{}, false }}
	if err := s2.Send(context.Background(), ChatKey{IntegrationID: "i1", ChatID: "c1"}, "x"); err != ErrSendNotMigrated {
		t.Fatalf("查无凭据应 ErrSendNotMigrated: %v", err)
	}
}
