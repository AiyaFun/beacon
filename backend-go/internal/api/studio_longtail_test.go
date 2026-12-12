package api

import (
	"strings"
	"testing"

	"iyunci.cn/beacon/internal/store"
)

// 轮11 组4：studio 长尾挂卡的端点联调（端点均既有，本测钉住 SPA 所依赖的契约与闸门）。
func TestStudioLongTailSynthetic(t *testing.T) {
	a, mem := testApp(t)
	h := webSession(mem, "owner")
	mem.Drafts = []store.DraftRec{{ID: "d1", AccountID: "acc1", Title: "稿一", Platform: "douyin", Status: "editing"}}
	mem.Versions = map[string][]store.VersionRec{"d1": {{Seq: 1, AuthorType: "ai", Content: "第一段正文。\n\n第二段正文，讲一个故事。"}}}
	label := "封面A"
	did := "d1"
	mem.MediaAssets = []store.MediaRec{{ID: "cv1", WorkspaceID: "ws1", Kind: "cover", Mime: "image/png", Label: &label, DraftID: &did}}

	// 封面列表 + 设为封面往返
	rec := do(a, "POST", "/api/app/studio/covers/draft", h, `{"draftId":"d1"}`)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "封面A") {
		t.Fatalf("covers/draft: %d %s", rec.Code, rec.Body.String())
	}
	rec = do(a, "POST", "/api/app/studio/covers/set", h, `{"draftId":"d1","assetId":"cv1"}`)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"coverAssetId":"cv1"`) {
		t.Fatalf("covers/set: %d %s", rec.Code, rec.Body.String())
	}
	// 设不存在的封面被拒
	rec = do(a, "POST", "/api/app/studio/covers/set", h, `{"draftId":"d1","assetId":"nope"}`)
	if !strings.Contains(rec.Body.String(), `"ok":false`) {
		t.Fatalf("坏封面应拒: %s", rec.Body.String())
	}
	// 风格档：存（描述太短被拒）→存成功→list→delete
	rec = do(a, "POST", "/api/app/studio/covers/style/save", h, `{"name":"短","description":"太短"}`)
	if !strings.Contains(rec.Body.String(), `"ok":false`) {
		t.Fatalf("短描述应拒: %s", rec.Body.String())
	}
	rec = do(a, "POST", "/api/app/studio/covers/style/save", h, `{"name":"暖阳","description":"暖黄色调，人物居中，大字标题在上方"}`)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "暖阳") {
		t.Fatalf("style save: %d %s", rec.Code, rec.Body.String())
	}
	rec = do(a, "POST", "/api/app/studio/covers/style/list", h, `{}`)
	if !strings.Contains(rec.Body.String(), "暖阳") {
		t.Fatalf("style list: %s", rec.Body.String())
	}
	// 图文卡导出：本地切段，不依赖渠道
	rec = do(a, "POST", "/api/app/studio/export-cards", h, `{"draftId":"d1"}`)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"cards"`) || !strings.Contains(rec.Body.String(), "AIGC") {
		t.Fatalf("export-cards: %d %s", rec.Code, rec.Body.String())
	}
	// Word 导出：base64 回来可下载
	rec = do(a, "POST", "/api/app/studio/export-deliverable", h, `{"draftId":"d1","format":"docx"}`)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"dataBase64"`) {
		t.Fatalf("export docx: %d %s", rec.Code, rec.Body.String())
	}
	// 配图 run：无生图渠道 → 如实失败不假生成（测试环境无 env 渠道）
	rec = do(a, "POST", "/api/app/studio/illustrations/run", h, `{"draftId":"d1","scenes":[{"prompt":"一只猫","caption":"猫"}]}`)
	if rec.Code == 200 && strings.Contains(rec.Body.String(), `"images"`) && strings.Contains(rec.Body.String(), "base64") {
		t.Fatalf("无渠道不应出图: %s", rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"ok":false`) && rec.Code != 501 {
		t.Fatalf("配图无渠道应如实报错: %d %s", rec.Code, rec.Body.String())
	}
	// run-skill：无模型渠道 → 501 未迁闸，不假跑
	mem.SkillInstalls = map[string]bool{"t1|sk1": true}
	mem.Skills = []store.ContentSkillRec{{ID: "sk1", Name: "技能甲", Enabled: true, IsBuiltin: true}}
	rec = do(a, "POST", "/api/app/studio/run-skill", h, `{"draftId":"d1","skillId":"sk1"}`)
	if rec.Code != 501 {
		t.Fatalf("run-skill 无渠道应 501: %d %s", rec.Code, rec.Body.String())
	}
	// 标题矩阵：无渠道如实失败
	rec = do(a, "POST", "/api/app/studio/title-matrix", h, `{"draftId":"d1"}`)
	if rec.Code == 200 && strings.Contains(rec.Body.String(), `"titles"`) {
		t.Fatalf("无渠道不应出标题: %s", rec.Body.String())
	}
	// SPA 已挂长尾卡（关键端点字串都在）
	rec = do(a, "GET", "/app-spa/studio", nil, "")
	for _, want := range []string{"covers/draft", "illustrations/plan", "run-skill", "title-matrix", "coach/diagnose", "export-cards"} {
		if !strings.Contains(rec.Body.String(), want) {
			t.Fatalf("spa studio 缺挂卡 %s", want)
		}
	}
}
