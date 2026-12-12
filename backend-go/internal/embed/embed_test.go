package embed

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// 合成验证（轮21）：固定向量假服务，绝不真调付费 embedding。
func TestEmbedPureLogic(t *testing.T) {
	if got := ProjectTo([]float64{3, 4}, Dim); len(got) != Dim {
		t.Fatalf("降维维度: %d", len(got))
	}
	if c := Cosine(FeatureHash("空调省电实测清单"), FeatureHash("空调省电实测清单")); c < 0.99 {
		t.Fatalf("同文本余弦应≈1: %v", c)
	}
	if c := Cosine(FeatureHash("空调省电实测"), FeatureHash("足球世界杯决赛")); c > 0.6 {
		t.Fatalf("不相关文本余弦不应高: %v", c)
	}
	if Cosine(nil, nil) != 0 || Cosine([]float64{1}, []float64{1, 2}) != 0 {
		t.Fatalf("坏向量余弦应 0")
	}
}

func TestRemoteEmbedderSynthetic(t *testing.T) {
	var gotBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b := make([]byte, 4096)
		n, _ := r.Body.Read(b)
		gotBody = string(b[:n])
		if !strings.Contains(r.Header.Get("Authorization"), "Bearer fake-key") {
			t.Errorf("应带 Bearer")
		}
		_, _ = w.Write([]byte(`{"data":[{"embedding":[1,0,0]},{"embedding":[0,1,0]}]}`))
	}))
	defer srv.Close()
	e := &RemoteEmbedder{BaseURL: srv.URL, APIKey: "fake-key", ModelID: "fake-m", Format: "openai"}
	vecs, err := e.Embed(context.Background(), []string{"甲", "乙"})
	if err != nil || len(vecs) != 2 || len(vecs[0]) != Dim {
		t.Fatalf("openai 报文: %v %d", err, len(vecs))
	}
	if !strings.Contains(gotBody, `"input":["甲","乙"]`) {
		t.Fatalf("openai 请求体: %s", gotBody)
	}
	// 条数不符应报错
	srv2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"data":[{"embedding":[1]}]}`))
	}))
	defer srv2.Close()
	e2 := &RemoteEmbedder{BaseURL: srv2.URL, APIKey: "k", ModelID: "m", Format: "openai"}
	if _, err := e2.Embed(context.Background(), []string{"甲", "乙"}); err == nil {
		t.Fatalf("条数不符应报错")
	}
	// 5xx 应报错
	srv3 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(503) }))
	defer srv3.Close()
	e3 := &RemoteEmbedder{BaseURL: srv3.URL, APIKey: "k", ModelID: "m", Format: "openai"}
	if _, err := e3.Embed(context.Background(), []string{"甲"}); err == nil || !strings.Contains(err.Error(), "503") {
		t.Fatalf("5xx 应报错: %v", err)
	}
	// minimax：参数 texts/type=db、base_resp 非 0 当失败
	srv4 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b := make([]byte, 4096)
		n, _ := r.Body.Read(b)
		if !strings.Contains(string(b[:n]), `"texts"`) {
			t.Errorf("minimax 应发 texts")
		}
		_, _ = w.Write([]byte(`{"vectors":[],"base_resp":{"status_code":2013,"status_msg":"missing required parameter"}}`))
	}))
	defer srv4.Close()
	e4 := &RemoteEmbedder{BaseURL: srv4.URL, APIKey: "k", ModelID: "embo", Format: "minimax"}
	if _, err := e4.Embed(context.Background(), []string{"甲"}); err == nil || !strings.Contains(err.Error(), "2013") {
		t.Fatalf("minimax base_resp 应报错: %v", err)
	}
}
