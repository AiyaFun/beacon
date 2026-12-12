package llm

import (
	"context"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// 批1：Responses / 出图 / 方舟视频 fake 服务器契约。
func TestResponsesClientContract(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/responses" || !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") {
			t.Fatalf("responses 路径/头: %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"output_text":"你好","model":"gpt-x","usage":{"input_tokens":3,"output_tokens":2}}`))
	}))
	defer srv.Close()
	c := &OpenAIClient{Name: "chatgpt", Model: "gpt-x", BaseURL: srv.URL + "/v1", APIKey: "test-only", UseResponses: true}
	res, err := c.CompleteFull(context.Background(), Request{Messages: []Message{{Role: "user", Content: "hi"}}})
	if err != nil || res.Text != "你好" || res.Usage.PromptTokens != 3 {
		t.Fatalf("responses: %v %+v", err, res)
	}
}

func TestImageAndArkFake(t *testing.T) {
	png := base64.StdEncoding.EncodeToString([]byte("PNGDATA"))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(r.URL.Path, "/images/generations") {
			_, _ = w.Write([]byte(`{"data":[{"b64_json":"` + png + `"}]}`))
			return
		}
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"视频分析结论"}}]}`))
	}))
	defer srv.Close()
	ic := &ImageClient{Model: "seedream", BaseURL: srv.URL + "/v3", APIKey: "test-only"}
	b, model, err := ic.Generate(context.Background(), "一只猫", "1728x2304")
	if err != nil || string(b) != "PNGDATA" || model != "seedream" {
		t.Fatalf("image: %v %s %s", err, b, model)
	}
	vc := &ArkVideoClient{Model: "doubao", BaseURL: srv.URL + "/v3", APIKey: "test-only"}
	out, err := vc.Analyze(context.Background(), "video", "https://cdn.example.com/a.mp4")
	if err != nil || out != "视频分析结论" {
		t.Fatalf("ark: %v %s", err, out)
	}
	if _, err := vc.Analyze(context.Background(), "video", "inline"); err == nil {
		t.Fatal("inline 上传应明确报错（需转存）")
	}
}
