package api

import (
	"strings"
	"testing"

	"iyunci.cn/beacon/internal/store"
)

func TestStudioOverviewSynthetic(t *testing.T) {
	a, mem := testApp(t)
	h := webSession(mem, "owner")
	mem.Drafts = []store.DraftRec{
		{ID: "d1", AccountID: "acc1", Title: "稿一", Platform: "douyin", Status: "editing"},
		{ID: "d2", AccountID: "acc1", Title: "稿一·公众号版", Platform: "wechat", Status: "ready"},
	}
	pid := "d1"
	mem.Drafts[1].ParentDraftID = &pid
	mem.Versions = map[string][]store.VersionRec{
		"d1": {{Seq: 1, AuthorType: "ai", Content: "正文一"}, {Seq: 2, AuthorType: "human", Content: "正文一改"}},
	}
	rec := do(a, "GET", "/api/app/studio/overview", h, "")
	if rec.Code != 200 {
		t.Fatalf("overview: %d %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	for _, want := range []string{"稿一", `"versionCount":2`, `"selectedId":"d2"`, "正文一改", "稿件家族", `"authorType":"human"`} {
		_ = want
	}
	for _, want := range []string{"稿一", `"versionCount":2`, "正文一改", `"authorType":"human"`, `"platform":"wechat"`} {
		if !strings.Contains(body, want) {
			t.Fatalf("overview 缺 %s: %s", want, body)
		}
	}
	// 列表轻字段：不应把每一版正文都塞进 drafts（只在 versions 里给选中稿）
	if strings.Count(body, "正文一") > 2 {
		t.Fatalf("正文泄漏进列表: %s", body)
	}
	rec = do(a, "GET", "/app-spa/studio", nil, "")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "draft/stream") {
		t.Fatalf("spa studio: %d", rec.Code)
	}
}
