package executor

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// 领取/回执契约与闸门全走 httptest fake，不碰真实浏览器与真实平台。

type fakeDriver struct {
	readRes  ReadResult
	readErr  error
	fill     FillResult
	clicked  bool
	readURLs []string
	shot     []byte
	shotErr  error
}

func (f *fakeDriver) OpenAndRead(_ context.Context, u string) (ReadResult, error) {
	f.readURLs = append(f.readURLs, u)
	return f.readRes, f.readErr
}
func (f *fakeDriver) FillPublish(_ context.Context, _ PlatformSelectors, _ PublishTask) (FillResult, error) {
	return f.fill, nil
}
func (f *fakeDriver) ClickPublish(context.Context) (bool, error) { return f.clicked, nil }
func (f *fakeDriver) Screenshot(context.Context) ([]byte, error) { return f.shot, f.shotErr }

func TestIsReadAllowed(t *testing.T) {
	cases := map[string]bool{
		"https://www.douyin.com/video/1":     true,
		"https://www.douyin.com.evil.com/x":  false,
		"http://www.douyin.com/x":            false,
		"https://evil.com/?u=www.douyin.com": false,
		"https://zhuanlan.zhihu.com/p/1":     true,
		"https://www.youtube.com:443/watch":  true,
		"https://www.youtube.com:8443/watch": false,
		"":                                   false,
		"not a url":                          false,
	}
	for raw, want := range cases {
		if got := IsReadAllowed(raw); got != want {
			t.Fatalf("IsReadAllowed(%q)=%v want %v", raw, got, want)
		}
	}
	if len(ReadAllowlistLabels()) != len(AllowedReadOrigins) {
		t.Fatal("labels 数量不对")
	}
}

func TestPublishButtonGate(t *testing.T) {
	if !IsPublishButton("发布") || !IsPublishButton("立即发布") {
		t.Fatal("白名单应放行")
	}
	for _, bad := range []string{"存草稿", "发布并存草稿", "定时发布", "发布 ", " 发布", "删除", ""} {
		if IsPublishButton(bad) {
			t.Fatalf("应拒绝 %q", bad)
		}
	}
	if _, ok := SelectorsFor("douyin"); !ok {
		t.Fatal("douyin 应有选择器")
	}
	if _, ok := SelectorsFor("wechat"); ok {
		t.Fatal("wechat 不在填表平台内")
	}
}

func TestGatedRunnerNeverClaims(t *testing.T) {
	hits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()
	r := &Runner{Client: NewClient(srv.URL, "tok")}
	if _, err := r.RunBrowserOnce(context.Background()); err != ErrBrowserNotMigrated {
		t.Fatalf("无驱动应闸门: %v", err)
	}
	if _, err := r.RunPublishOnce(context.Background(), "douyin"); err != ErrBrowserNotMigrated {
		t.Fatalf("无驱动发布应闸门: %v", err)
	}
	if hits != 0 {
		t.Fatalf("闸门时绝不发领取请求，实际 %d 次", hits)
	}
}

func TestBrowserTaskContractWithFakeDriver(t *testing.T) {
	var reports []map[string]any
	mux := http.NewServeMux()
	mux.HandleFunc("/api/ingest/tasks", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == "GET" {
			if r.Header.Get("x-beacon-ingest-token") != "tok" {
				t.Error("应带令牌头")
			}
			_, _ = w.Write([]byte(`{"ok":true,"task":{"id":"bt1","kind":"open_and_read","payload":{"url":"https://www.douyin.com/video/1"}}}`))
			return
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		reports = append(reports, body)
		_, _ = w.Write([]byte(`{"ok":true}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	drv := &fakeDriver{readRes: ReadResult{Text: "正文内容", FinalURL: "https://www.douyin.com/video/1"}}
	r := &Runner{Client: NewClient(srv.URL, "tok"), Driver: drv}
	got, err := r.RunBrowserOnce(context.Background())
	if err != nil || !got {
		t.Fatalf("RunBrowserOnce: %v %v", got, err)
	}
	if len(reports) != 1 || reports[0]["ok"] != true || reports[0]["result"] != "正文内容" {
		t.Fatalf("回执不对: %v", reports)
	}
	// 跳转到白名单外：不读回、报失败。
	drv2 := &fakeDriver{readRes: ReadResult{Text: "x", FinalURL: "https://evil.com/landing"}}
	r2 := &Runner{Client: NewClient(srv.URL, "tok"), Driver: drv2}
	reports = nil
	if _, err := r2.RunBrowserOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(reports) != 1 || reports[0]["ok"] != false || !strings.Contains(reports[0]["error"].(string), "清单以外") {
		t.Fatalf("跳转复验回执不对: %v", reports)
	}
}

func TestPublishContractWithFakeDriver(t *testing.T) {
	var receipts []map[string]any
	mux := http.NewServeMux()
	mux.HandleFunc("/api/publish/tasks", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"ok":true,"tasks":[{"id":"pt1","platform":"douyin","title":"标题","content":"正文"}]}`))
	})
	mux.HandleFunc("/api/publish/receipt", func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		receipts = append(receipts, body)
		_, _ = w.Write([]byte(`{"ok":true}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	// 默认只填不点。
	r := &Runner{Client: NewClient(srv.URL, "tok"), Driver: &fakeDriver{fill: FillResult{TitleOK: true, BodyOK: true}}}
	n, err := r.RunPublishOnce(context.Background(), "douyin")
	if err != nil || n != 1 || len(receipts) != 1 || receipts[0]["status"] != "filled" {
		t.Fatalf("只填不点: %d %v %v", n, err, receipts)
	}
	// 显式代点且填成才点。
	receipts = nil
	r2 := &Runner{Client: NewClient(srv.URL, "tok"), Driver: &fakeDriver{fill: FillResult{TitleOK: true, BodyOK: true}, clicked: true}, AutoClick: true}
	if _, err := r2.RunPublishOnce(context.Background(), "douyin"); err != nil {
		t.Fatal(err)
	}
	if receipts[0]["status"] != "published" {
		t.Fatalf("代点回执: %v", receipts)
	}
	// 没填全：failed，绝不点。
	receipts = nil
	r3 := &Runner{Client: NewClient(srv.URL, "tok"), Driver: &fakeDriver{fill: FillResult{TitleOK: true, BodyOK: false, Reason: "正文框没找到"}, clicked: true}, AutoClick: true}
	if _, err := r3.RunPublishOnce(context.Background(), "douyin"); err != nil {
		t.Fatal(err)
	}
	if receipts[0]["status"] != "failed" {
		t.Fatalf("未填全应 failed: %v", receipts)
	}
}

func TestSelfCheckFake(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/ingest/version", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"ok":true,"latest":"1.2.3"}`))
	})
	mux.HandleFunc("/api/ingest/competitor", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"ok":true,"workspace":"ws1"}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	r := &Runner{Client: NewClient(srv.URL, "tok")}
	chk := r.Check(context.Background())
	if !chk.VersionOK || !chk.HandshakeOK || chk.DriverReady {
		t.Fatalf("自检: %+v", chk)
	}
}
