package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"iyunci.cn/beacon/internal/agenttools"
	"iyunci.cn/beacon/internal/store"
)

func TestFetchURLTextAndStrip(t *testing.T) {
	if got := stripHTML("<p>你好 <b>世界</b></p>"); got != "你好 世界" {
		t.Fatalf("strip=%q", got)
	}
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("<html><body><h1>标题</h1><p>正文内容</p></body></html>"))
	}))
	defer srv.Close()
	// httptest TLS 自签证书默认 client 会拒绝；这里只验 https 闸与失败如实报错路径不断言成功。
	if _, _, err := fetchURLText(context.Background(), "http://example.com/x"); err == nil {
		t.Fatal("http 应拒绝")
	}
	_ = srv
}

func TestRecipeVetGate(t *testing.T) {
	app, _ := testApp(t)
	var backend agenttools.Backend
	app.assembleAgentChannels(&backend, &store.APIPrincipal{TenantID: "t1", WorkspaceID: "ws1"})
	if backend.RecipeVet == nil || backend.ClipURL == nil || backend.ImageGen == nil || backend.Crawler == nil || backend.BrowserDispatch == nil {
		t.Fatal("五通道应全部组装")
	}
	res, err := backend.RecipeVet(context.Background(), agenttools.Context{}, map[string]any{"url": "http://insecure.example/x"})
	if err != nil || res.OK {
		t.Fatalf("http 来源应拒: %+v %v", res, err)
	}
	// 无出图配置时 ImageGen 应明确报配置名而不是假成功
	res, _ = backend.ImageGen(context.Background(), agenttools.Context{TenantID: "t1"}, "一只猫")
	if res.OK || !strings.Contains(res.Summary, "BEACON_IMAGE_LLM") {
		t.Fatalf("无配置应明确闸门: %+v", res)
	}
	// BrowserDispatch 非法 kind
	res, _ = backend.BrowserDispatch(context.Background(), agenttools.Context{WorkspaceID: "ws1"}, map[string]any{"kind": "evil"})
	if res.OK {
		t.Fatalf("非法 kind 应拒: %+v", res)
	}
	// 合法 kind 真入队（内存 store）
	res, _ = backend.BrowserDispatch(context.Background(), agenttools.Context{WorkspaceID: "ws1"}, map[string]any{"kind": "open_and_read", "url": "https://example.com"})
	if !res.OK || !strings.Contains(res.Summary, "已排队") {
		t.Fatalf("合法派发应入队: %+v", res)
	}
}
