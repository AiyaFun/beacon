package executor

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// screenshotServer 捕获现有浏览器任务回执 POST /api/ingest/tasks 的 body。
func screenshotServer(t *testing.T, reports *[]map[string]any, hits *int) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/api/ingest/tasks", func(w http.ResponseWriter, r *http.Request) {
		*hits++
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		*reports = append(*reports, body)
		_, _ = w.Write([]byte(`{"ok":true}`))
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func TestScreenshotReceiptSuccess(t *testing.T) {
	var reports []map[string]any
	hits := 0
	srv := screenshotServer(t, &reports, &hits)
	drv := &fakeDriver{shot: []byte{0x89, 'P', 'N', 'G'}}
	r := &Runner{Client: NewClient(srv.URL, "tok"), Driver: drv}
	ok, err := r.ScreenshotAndReport(context.Background(), "bt-shot")
	if err != nil || !ok {
		t.Fatalf("截图成功应 (true,nil): %v %v", ok, err)
	}
	if len(reports) != 1 {
		t.Fatalf("应回执 1 次: %v", reports)
	}
	b := reports[0]
	if b["taskId"] != "bt-shot" || b["ok"] != true || b["result"] != "截图成功" {
		t.Fatalf("成功回执字段不对: %v", b)
	}
	if _, hasErr := b["error"]; hasErr {
		t.Fatalf("成功回执不应带 error: %v", b)
	}
	data, _ := b["data"].(map[string]any)
	if data == nil || data["screenshotBytes"] != float64(4) || data["screenshotFormat"] != "png" {
		t.Fatalf("成功回执 data 不对: %v", b)
	}
}

func TestScreenshotReceiptFailure(t *testing.T) {
	var reports []map[string]any
	hits := 0
	srv := screenshotServer(t, &reports, &hits)
	drv := &fakeDriver{shotErr: errors.New("capture failed: CDP disconnected")}
	r := &Runner{Client: NewClient(srv.URL, "tok"), Driver: drv}
	ok, err := r.ScreenshotAndReport(context.Background(), "bt-shot2")
	if err != nil || ok {
		t.Fatalf("截图失败应已回执且 (false,nil): %v %v", ok, err)
	}
	if len(reports) != 1 || reports[0]["ok"] != false || !strings.Contains(reports[0]["error"].(string), "CDP disconnected") {
		t.Fatalf("失败回执应如实带 error: %v", reports)
	}
	if _, hasResult := reports[0]["result"]; hasResult {
		t.Fatalf("失败回执不应带 result: %v", reports[0])
	}
}

func TestScreenshotReceiptEmptyFails(t *testing.T) {
	var reports []map[string]any
	hits := 0
	srv := screenshotServer(t, &reports, &hits)
	r := &Runner{Client: NewClient(srv.URL, "tok"), Driver: &fakeDriver{shot: []byte{}}}
	ok, err := r.ScreenshotAndReport(context.Background(), "bt-shot3")
	if err != nil || ok || len(reports) != 1 || reports[0]["ok"] != false || !strings.Contains(reports[0]["error"].(string), "截图为空") {
		t.Fatalf("空截图应失败回执: %v %v %v", ok, err, reports)
	}
}

func TestScreenshotReceiptNoDriverGate(t *testing.T) {
	var reports []map[string]any
	hits := 0
	srv := screenshotServer(t, &reports, &hits)
	r := &Runner{Client: NewClient(srv.URL, "tok")} // Driver=nil 无 CDP/未连接闸门
	ok, err := r.ScreenshotAndReport(context.Background(), "bt-shot4")
	if ok || err != ErrBrowserNotMigrated {
		t.Fatalf("无驱动应明确闸门: %v %v", ok, err)
	}
	if hits != 0 || len(reports) != 0 {
		t.Fatalf("闸门时绝不发回执请求: hits=%d reports=%v", hits, reports)
	}
}
