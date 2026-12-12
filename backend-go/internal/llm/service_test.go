package llm

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Gateway 编排：记账恰一次、失败 release 配额、JSON 重试后如实报错（不降级假内容）。
func TestGatewayCompleteRecordAndRelease(t *testing.T) {
	mode := "ok"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch mode {
		case "ok":
			_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"{\"a\":1}"}}],"usage":{"prompt_tokens":3,"completion_tokens":2}}`))
		case "badjson":
			_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"not json"}}]}`))
		default:
			w.WriteHeader(500)
			_, _ = w.Write([]byte("boom"))
		}
	}))
	defer srv.Close()
	res := &Resolver{Env: EnvConfig{BaseURL: srv.URL, APIKey: "EK", Model: "m"}}
	var records []UsageRecord
	g := &Gateway{
		Quota:  &QuotaGate{Enabled: true, Counter: NewMemoryCounter(), PlanOf: func(string) string { return "personal" }},
		Record: func(_ context.Context, r UsageRecord) { records = append(records, r) },
	}
	out, err := g.Complete(context.Background(), "t1", res, Request{Fn: "chat", JSON: true, Messages: []Message{{Role: "user", Content: "x"}}}, "")
	if err != nil || out.Text != `{"a":1}` || out.Source != "env" {
		t.Fatalf("complete: %v %+v", err, out)
	}
	if len(records) != 1 || records[0].PromptTokens != 3 || records[0].Source != "env" {
		t.Fatalf("记账恰一次: %+v", records)
	}
	mode = "badjson"
	if _, err := g.Complete(context.Background(), "t1", res, Request{Fn: "chat", JSON: true, Messages: []Message{{Role: "user", Content: "x"}}}, ""); err == nil {
		t.Fatal("JSON 两次不合法应如实报错（不降级假内容）")
	}
	mode = "fail"
	if _, err := g.Complete(context.Background(), "t1", res, Request{Fn: "chat", Messages: []Message{{Role: "user", Content: "x"}}}, ""); err == nil {
		t.Fatal("上游 500 应报错")
	}
	if len(records) != 1 {
		t.Fatalf("失败不记账: %+v", records)
	}
}

func TestGatewayStreamRecordsOnce(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"你好世界\"}}]}\n\ndata: [DONE]\n\n"))
	}))
	defer srv.Close()
	res := &Resolver{Env: EnvConfig{BaseURL: srv.URL, APIKey: "EK", Model: "m"}}
	var records []UsageRecord
	g := &Gateway{Record: func(_ context.Context, r UsageRecord) { records = append(records, r) }}
	ch, err := g.Stream(context.Background(), "t1", res, Request{Fn: "chat", Messages: []Message{{Role: "user", Content: "x"}}}, "")
	if err != nil {
		t.Fatal(err)
	}
	var sb strings.Builder
	for d := range ch {
		sb.WriteString(d)
	}
	if sb.String() != "你好世界" || len(records) != 1 || records[0].CompletionTokens != 1 {
		t.Fatalf("流记账（4 rune/3=1）: %q %+v", sb.String(), records)
	}
}
