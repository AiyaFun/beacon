package api

import (
	"strings"
	"testing"
	"time"

	"iyunci.cn/beacon/internal/store"
)

func TestMediaPagesSynthetic(t *testing.T) {
	a, mem := testApp(t)
	h := webSession(mem, "owner")
	now := time.Now()
	label := "封面一"
	mem.MediaAssets = []store.MediaRec{
		{ID: "im1", WorkspaceID: "ws1", Kind: "cover", Mime: "image/png", Label: &label, Pinned: true, Meta: `{"scene":"城市夜景"}`, CreatedAt: now},
		{ID: "im2", WorkspaceID: "ws1", Kind: "portrait", Mime: "image/png", CreatedAt: now},
		{ID: "im3", WorkspaceID: "ws1", Kind: "cover", Mime: "image/png", CreatedAt: now.Add(-time.Hour)},
	}
	content := strings.Repeat("长", 350)
	mem.ClipsSeed = []struct {
		WorkspaceID string
		AccountID   *string
		Row         store.ClipFull
	}{
		{WorkspaceID: "ws1", Row: store.ClipFull{ID: "cl1", Title: "剪藏文章", Points: `["要点一"]`, Content: &content, State: "open", CreatedAt: now}},
	}
	mem.ArkChannels = 1
	rec := do(a, "GET", "/api/app/images/overview", h, "")
	if rec.Code != 200 {
		t.Fatalf("images: %d %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	for _, want := range []string{"封面一", `"pinnedCount":1`, `"url":"/api/media/im1"`, "城市夜景", `"configured":false`, "温柔知识卡"} {
		if !strings.Contains(body, want) {
			t.Fatalf("images 缺 %s: %s", want, body)
		}
	}
	// 置顶往返（既有 MediaPin 落库面）
	rec = do(a, "POST", "/api/app/images/pin", h, `{"id":"im3","pinned":true}`)
	if rec.Code != 200 || !mem.MediaAssets[2].Pinned {
		t.Fatalf("pin: %d %s", rec.Code, rec.Body.String())
	}
	rec = do(a, "GET", "/api/app/library/overview", h, "")
	body = rec.Body.String()
	for _, want := range []string{"剪藏文章", "要点一", `"chars":350`, `"hasArkChannel":true`, "仅供分析"} {
		if !strings.Contains(body, want) {
			t.Fatalf("library 缺 %s: %s", want, body)
		}
	}
	// excerpt 截 300 字
	if strings.Contains(body, strings.Repeat("长", 301)) {
		t.Fatalf("剪藏摘要未截断")
	}
	// 素材 CRUD 往返 + 校验
	rec = do(a, "POST", "/api/app/material/create", h, `{"type":"experience","content":"我开过三年小店","tags":["创业"]}`)
	if rec.Code != 200 {
		t.Fatalf("material create: %d %s", rec.Code, rec.Body.String())
	}
	rec = do(a, "POST", "/api/app/material/create", h, `{"type":"experience","content":"短"}`)
	if rec.Code != 400 {
		t.Fatalf("短内容应 400: %d", rec.Code)
	}
	rec = do(a, "POST", "/api/app/material/create", h, `{"type":"bogus","content":"内容足够长"}`)
	if rec.Code != 400 {
		t.Fatalf("坏类型应 400: %d", rec.Code)
	}
	rec = do(a, "GET", "/api/app/material/overview", h, "")
	if !strings.Contains(rec.Body.String(), "我开过三年小店") || !strings.Contains(rec.Body.String(), `"experience":1`) {
		t.Fatalf("material overview: %s", rec.Body.String())
	}
	id := mem.MaterialsFullSeed[0].Row.ID
	rec = do(a, "POST", "/api/app/material/delete", h, `{"id":"`+id+`"}`)
	if rec.Code != 200 || len(mem.MaterialsFullSeed) != 0 {
		t.Fatalf("material delete: %d", rec.Code)
	}
	for _, spa := range []string{"/app-spa/images", "/app-spa/library", "/app-spa/material"} {
		rec = do(a, "GET", spa, nil, "")
		if rec.Code != 200 {
			t.Fatalf("spa %s: %d", spa, rec.Code)
		}
	}
}
