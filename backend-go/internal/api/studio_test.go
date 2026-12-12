package api

import (
	"encoding/base64"
	"strings"
	"testing"

	"iyunci.cn/beacon/internal/store"
)

func TestStudioDomain(t *testing.T) {
	a, mem := testApp(t)
	h := webSession(mem, "editor")
	mem.Drafts = []store.DraftRec{{ID: "d1", AccountID: "acc1", Title: "原稿", Platform: "douyin", Status: "editing"}}
	mem.Versions = map[string][]store.VersionRec{"d1": {{Seq: 1, AuthorType: "ai", Content: "第一版正文"}}}
	// 人工终稿：seq 顺延 + diff 字数
	rec := do(a, "POST", "/api/app/studio/human-version", h, `{"draftId":"d1","content":"人工改过的正文长一点"}`)
	if rec.Code != 200 || len(mem.Versions["d1"]) != 2 || mem.Versions["d1"][1].AuthorType != "human" {
		t.Fatalf("human %s %+v", rec.Body.String(), mem.Versions["d1"])
	}
	// 恢复旧版：新增一版而非改历史
	rec = do(a, "POST", "/api/app/studio/restore-version", h, `{"draftId":"d1","seq":1}`)
	if rec.Code != 200 || len(mem.Versions["d1"]) != 3 || mem.Versions["d1"][2].Content != "第一版正文" {
		t.Fatalf("restore %s", rec.Body.String())
	}
	rec = do(a, "POST", "/api/app/studio/restore-version", h, `{"draftId":"d1","seq":3}`)
	if !strings.Contains(rec.Body.String(), "这已经是当前版本了") {
		t.Fatalf("restore 当前版闸 %s", rec.Body.String())
	}
	// 兄弟稿：挂到根下
	rec = do(a, "POST", "/api/app/studio/save-as-sibling", h, `{"draftId":"d1","content":"知乎版","skillName":"排版","skillPlatform":"zhihu"}`)
	if rec.Code != 200 || len(mem.Drafts) != 2 || mem.Drafts[1].Platform != "zhihu" || mem.Drafts[1].ParentDraftID == nil || *mem.Drafts[1].ParentDraftID != "d1" {
		t.Fatalf("sibling %s %+v", rec.Body.String(), mem.Drafts)
	}
	// 建稿 paste：首版 human
	rec = do(a, "POST", "/api/app/studio/create-draft", h, `{"mode":"paste","text":"我自己写的一稿\n第二行"}`)
	if rec.Code != 200 || len(mem.Drafts) != 3 {
		t.Fatalf("create paste %s", rec.Body.String())
	}
	newID := mem.Drafts[2].ID
	if len(mem.Versions[newID]) != 1 || mem.Versions[newID][0].AuthorType != "human" || mem.Drafts[2].Title != "我自己写的一稿" {
		t.Fatalf("paste 首版 %+v title=%s", mem.Versions[newID], mem.Drafts[2].Title)
	}
	// idea 模式：无可用模型渠道时明确 501（有渠道走真展开，见 studio_llm 测试）
	rec = do(a, "POST", "/api/app/studio/create-draft", h, `{"mode":"idea","text":"想写个选题"}`)
	if rec.Code != 501 {
		t.Fatalf("idea 应501 得%d", rec.Code)
	}
	// 采纳标题：红线闸
	mem.Redlines = []store.RedlineWord{{Word: "绝密词"}}
	rec = do(a, "POST", "/api/app/studio/adopt-title", h, `{"draftId":"d1","title":"含绝密词的标题"}`)
	if !strings.Contains(rec.Body.String(), "内容命中合规红线") {
		t.Fatalf("redline %s", rec.Body.String())
	}
	rec = do(a, "POST", "/api/app/studio/adopt-title", h, `{"draftId":"d1","title":"正常新标题"}`)
	if rec.Code != 200 || mem.Drafts[0].Title != "正常新标题" {
		t.Fatalf("adopt %s", rec.Body.String())
	}
	// 登记发布：声明闸 + 无链接 warning + 重复登记不新增
	rec = do(a, "POST", "/api/app/studio/register-publish", h, `{"draftId":"d1"}`)
	if !strings.Contains(rec.Body.String(), "AI 使用声明") {
		t.Fatalf("aigc闸 %s", rec.Body.String())
	}
	rec = do(a, "POST", "/api/app/studio/register-publish", h, `{"draftId":"d1","aigcConfirmed":true}`)
	if rec.Code != 200 || len(mem.RegRecords) != 1 || !strings.Contains(rec.Body.String(), "自动回流将不可用") {
		t.Fatalf("register %s regs=%+v", rec.Body.String(), mem.RegRecords)
	}
	if mem.Drafts[0].Status != "published" {
		t.Fatal("登记后草稿应 published")
	}
	do(a, "POST", "/api/app/studio/register-publish", h, `{"draftId":"d1","aigcConfirmed":true}`)
	if len(mem.RegRecords) != 1 {
		t.Fatalf("重复登记应更新旧记录，得 %d 条", len(mem.RegRecords))
	}
	// 删稿：开着工单拦截
	mem.BlockingWorkItems = map[string]int{"d1": 1}
	rec = do(a, "POST", "/api/app/studio/delete-draft", h, `{"draftId":"d1"}`)
	if !strings.Contains(rec.Body.String(), "还开着的内容工单") {
		t.Fatalf("delete 工单闸 %s", rec.Body.String())
	}
	mem.BlockingWorkItems = map[string]int{}
	rec = do(a, "POST", "/api/app/studio/delete-draft", h, `{"draftId":"d1"}`)
	if rec.Code != 200 || len(mem.Drafts) != 2 {
		t.Fatalf("delete %s drafts=%d", rec.Body.String(), len(mem.Drafts))
	}
	if mem.RegRecords[0].DraftID != nil {
		t.Fatal("删稿应摘掉发布记录 draftId 而非连删")
	}
	// 风格预设
	rec = do(a, "POST", "/api/app/studio/covers/style/save", h, `{"name":"夜景","description":"深蓝夜景大字标题居中"}`)
	if rec.Code != 200 || len(mem.StylePresets) != 1 {
		t.Fatalf("style save %s", rec.Body.String())
	}
	rec = do(a, "POST", "/api/app/studio/covers/style/save", h, `{"name":"x","description":"短"}`)
	if !strings.Contains(rec.Body.String(), "描述写具体一点") {
		t.Fatalf("style 描述闸 %s", rec.Body.String())
	}
	// 形象库：人像同意闸 + 保存成功回列表
	img := base64.StdEncoding.EncodeToString([]byte("fakepngbytes"))
	rec = do(a, "POST", "/api/app/studio/covers/library/save", h, `{"dataUrl":"data:image/png;base64,`+img+`","kind":"portrait"}`)
	if !strings.Contains(rec.Body.String(), "单独同意") {
		t.Fatalf("portrait 同意闸 %s", rec.Body.String())
	}
	rec = do(a, "POST", "/api/app/studio/covers/library/save", h, `{"dataUrl":"data:image/png;base64,`+img+`","kind":"portrait","consented":true}`)
	if rec.Code != 200 || len(mem.MediaAssets) != 1 {
		t.Fatalf("library save %s", rec.Body.String())
	}
	// 设封面：非 cover 素材不可
	mem.MediaAssets = append(mem.MediaAssets, store.MediaRec{ID: "cv1", WorkspaceID: "ws1", Kind: "cover", Mime: "image/png"})
	mem.Drafts = append(mem.Drafts, store.DraftRec{ID: "d9", AccountID: "acc1", Title: "封面稿", Platform: "douyin", Status: "editing"})
	rec = do(a, "POST", "/api/app/studio/covers/set", h, `{"draftId":"d9","assetId":"cv1"}`)
	if rec.Code != 200 || !mem.MediaAssets[1].Pinned {
		t.Fatalf("set cover %s pinned=%v", rec.Body.String(), mem.MediaAssets[1].Pinned)
	}
	// LLM 类：有正文、无渠道 -> 501 配置闸门（批1已接真调用，见 studio_llm_test 成功路）
	for _, p := range []string{"/api/app/studio/draft", "/api/app/studio/rewrite", "/api/app/studio/title-matrix", "/api/app/studio/derive"} {
		rec = do(a, "POST", p, h, `{"text":"一段正文","platform":"douyin"}`)
		if rec.Code != 501 {
			t.Fatalf("无渠道闸门 %s 得%d %s", p, rec.Code, rec.Body.String())
		}
	}
	rec = do(a, "POST", "/api/app/studio/illustrations/run", h, `{"scenes":[{"prompt":"一只猫"}]}`)
	if rec.Code != 501 {
		t.Fatalf("无出图渠道应501 得%d %s", rec.Code, rec.Body.String())
	}
	// viewer 写闸
	webSession(mem, "viewer")
	rec = do(a, "POST", "/api/app/studio/human-version", h, `{"draftId":"d9","content":"x"}`)
	if rec.Code != 403 {
		t.Fatalf("viewer 应403 得%d", rec.Code)
	}
}
