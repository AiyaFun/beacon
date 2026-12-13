package api

import (
	"strings"
	"testing"

	"iyunci.cn/beacon/internal/store"
)

func TestPublishPlanWriteSynthetic(t *testing.T) {
	a, mem := testApp(t)
	h := webSession(mem, "owner")
	pid := "d1"
	mem.Drafts = []store.DraftRec{
		{ID: "d1", AccountID: "acc1", Title: "原稿", Platform: "douyin", Status: "editing"},
		{ID: "d2", AccountID: "acc1", Title: "红书版", Platform: "xiaohongshu", Status: "editing", ParentDraftID: &pid},
	}
	mem.Versions = map[string][]store.VersionRec{
		"d1": {{Seq: 1, AuthorType: "ai", Content: "原稿正文"}},
		"d2": {{Seq: 1, AuthorType: "ai", Content: "红书改写正文"}},
	}
	// AIGC 未确认拒
	rec := do(a, "POST", "/api/app/publish/plans/create", h, `{"draftId":"d1","platforms":["douyin"],"aigcConfirmed":false}`)
	if !strings.Contains(rec.Body.String(), "AI 使用声明") {
		t.Fatalf("未确认应拒: %s", rec.Body.String())
	}
	// 本区外草稿拒（accX 的稿）
	mem.Drafts = append(mem.Drafts, store.DraftRec{ID: "dX", AccountID: "accX", Title: "别人的", Platform: "douyin"})
	mem.Versions["dX"] = []store.VersionRec{{Seq: 1, Content: "别人的正文"}}
	rec = do(a, "POST", "/api/app/publish/plans/create", h, `{"draftId":"dX","platforms":["douyin"],"aigcConfirmed":true}`)
	if !strings.Contains(rec.Body.String(), "草稿不存在") {
		t.Fatalf("他人草稿应拒: %s", rec.Body.String())
	}
	// 建计划：抖音用原稿、小红书用派生稿、公众号退回原稿标 usedBaseDraft
	rec = do(a, "POST", "/api/app/publish/plans/create", h, `{"draftId":"d1","platforms":["douyin","xiaohongshu","wechat"],"aigcConfirmed":true}`)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"planId"`) {
		t.Fatalf("create: %d %s", rec.Code, rec.Body.String())
	}
	if len(mem.PublishPlans) != 1 || len(mem.PublishPlans[0].Tasks) != 3 {
		t.Fatalf("计划任务数: %+v", mem.PublishPlans)
	}
	byPlat := map[string]store.PublishTaskFull{}
	for _, tk := range mem.PublishPlans[0].Tasks {
		byPlat[tk.Platform] = tk
		if tk.Status != "ready" {
			t.Fatalf("新任务应 ready: %+v", tk)
		}
	}
	if byPlat["xiaohongshu"].Content != "红书改写正文" || strings.Contains(byPlat["xiaohongshu"].Extra, `"usedBaseDraft":true`) {
		t.Fatalf("派生稿口径: %+v", byPlat["xiaohongshu"])
	}
	if !strings.Contains(byPlat["wechat"].Extra, `"usedBaseDraft":true`) || byPlat["wechat"].Channel != "api" {
		t.Fatalf("公众号退回原稿应标: %+v", byPlat["wechat"])
	}
	wxID := byPlat["wechat"].ID
	// 直发闸关闭（无测试号）→ 如实拒且状态不变
	rec = do(a, "POST", "/api/app/publish/api-run", h, `{"taskId":"`+wxID+`"}`)
	if !strings.Contains(rec.Body.String(), "直发闸门未开启") {
		t.Fatalf("闸关应拒: %s", rec.Body.String())
	}
	// 非 api 平台直发拒
	rec = do(a, "POST", "/api/app/publish/api-run", h, `{"taskId":"`+byPlat["douyin"].ID+`"}`)
	if !strings.Contains(rec.Body.String(), "没有官方接口直发通道") {
		t.Fatalf("非 api 应拒: %s", rec.Body.String())
	}
	// 注入假渠道：公众号成功 → submitted + media_id 落 externalRef；再点防双发
	apiPublisherOverride = func(task *store.RunTask, submit bool) apiPublishResult {
		return apiPublishResult{OK: true, MediaID: "media_test_1"}
	}
	defer func() { apiPublisherOverride = nil }()
	rec = do(a, "POST", "/api/app/publish/api-run", h, `{"taskId":"`+wxID+`","submitToPublish":true}`)
	if !strings.Contains(rec.Body.String(), `"ok":true`) || !strings.Contains(rec.Body.String(), "提交群发") {
		t.Fatalf("假渠道直发: %s", rec.Body.String())
	}
	wxStatus := ""
	for _, pl := range mem.PublishPlans {
		for _, tk := range pl.Tasks {
			if tk.ID == wxID {
				wxStatus = tk.Status
			}
		}
	}
	if wxStatus != "submitted" {
		t.Fatalf("公众号应 submitted 不是 published: %s", wxStatus)
	}
	rec = do(a, "POST", "/api/app/publish/api-run", h, `{"taskId":"`+wxID+`"}`)
	if !strings.Contains(rec.Body.String(), "不能重复直发") {
		t.Fatalf("重复直发应拒: %s", rec.Body.String())
	}
	// 假渠道失败 → failed 落库
	rec = do(a, "POST", "/api/app/publish/plans/create", h, `{"draftId":"d1","platforms":["weibo"],"aigcConfirmed":true}`)
	plan2 := mem.PublishPlans[0]
	wbID := plan2.Tasks[0].ID
	apiPublisherOverride = func(task *store.RunTask, submit bool) apiPublishResult {
		return apiPublishResult{OK: false, Error: "测试号授权过期"}
	}
	rec = do(a, "POST", "/api/app/publish/api-run", h, `{"taskId":"`+wbID+`"}`)
	if !strings.Contains(rec.Body.String(), "测试号授权过期") {
		t.Fatalf("渠道失败回执: %s", rec.Body.String())
	}
	{
		found := false
		for _, pl := range mem.PublishPlans {
			for _, tk := range pl.Tasks {
				if tk.ID == wbID && tk.Status == "failed" {
					found = true
				}
			}
		}
		if !found {
			t.Fatalf("失败应落 failed")
		}
	}
	// 微博成功 → published（走回执同一段）
	apiPublisherOverride = func(task *store.RunTask, submit bool) apiPublishResult {
		return apiPublishResult{OK: true, URL: "https://weibo.com/test/1"}
	}
	rec = do(a, "POST", "/api/app/publish/plans/create", h, `{"draftId":"d1","platforms":["weibo"],"aigcConfirmed":true}`)
	var wb2 string
	for _, pl := range mem.PublishPlans {
		for _, tk := range pl.Tasks {
			if tk.Platform == "weibo" && tk.Status == "ready" {
				wb2 = tk.ID
			}
		}
	}
	rec = do(a, "POST", "/api/app/publish/api-run", h, `{"taskId":"`+wb2+`"}`)
	if !strings.Contains(rec.Body.String(), "已发到微博") {
		t.Fatalf("微博直发: %s", rec.Body.String())
	}

	// 多平台差异化适配接口 + overrides 落库 + 按 draftId 读计划
	rec = do(a, "POST", "/api/app/publish/adapt", h, `{"draftId":"d1","platforms":["xiaohongshu","wechat"],"baseTags":["AI效率","自媒体"]}`)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"xiaohongshu"`) || !strings.Contains(rec.Body.String(), `"3:4"`) || !strings.Contains(rec.Body.String(), `"2.35:1"`) {
		t.Fatalf("publishAdapt: code=%d body=%s", rec.Code, rec.Body.String())
	}
	rec = do(a, "POST", "/api/app/publish/plans/create", h, `{"draftId":"d1","platforms":["xiaohongshu"],"aigcConfirmed":true,"overrides":{"xiaohongshu":{"title":"💡 专属标题","content":"小红书定制正文","tags":["效率神器","运营"],"firstComment":"评论区扣1领取","style":"小红书种草体","coverRatio":"3:4","coverFormat":"webp"}}}`)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"ok":true`) {
		t.Fatalf("create with overrides: %s", rec.Body.String())
	}
	rec = do(a, "POST", "/api/app/publish/plans/read", h, `{"draftId":"d1"}`)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"效率神器"`) || !strings.Contains(rec.Body.String(), `"3:4"`) || !strings.Contains(rec.Body.String(), `"小红书种草体"`) {
		t.Fatalf("read by draftId with overrides: %s", rec.Body.String())
	}
}
