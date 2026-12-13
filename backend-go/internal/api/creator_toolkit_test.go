package api

import (
	"strings"
	"testing"

	"iyunci.cn/beacon/internal/store"
)

func TestCreatorToolkitAndMemoryToggle(t *testing.T) {
	a, mem := testApp(t)
	h := webSession(mem, "owner")
	mem.AgentData = &store.AgentDataState{StudioAccounts: map[string]store.StudioAccountRow{"acc1": {ID: "acc1", PersonaCard: "{}"}}}

	// 1. 新增一条记忆并测试单独切换 active=false / active=true（修复前会被拦截或强制写回 true）
	rec := do(a, "POST", "/api/app/persona/memory/add", h, `{"type":"preference","content":"开头第一句直接给结论，不要写寒暄套话"}`)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"ok":true`) {
		t.Fatalf("add memory: %s", rec.Body.String())
	}
	var memID string
	for _, m := range mem.Memories {
		if strings.Contains(m.Content, "开头第一句直接给结论") {
			memID = m.ID
		}
	}
	if memID == "" {
		t.Fatalf("memory not found in store")
	}
	rec = do(a, "POST", "/api/app/persona/memory/update", h, `{"id":"`+memID+`","active":false}`)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"ok":true`) {
		t.Fatalf("toggle memory off: %s", rec.Body.String())
	}
	for _, m := range mem.Memories {
		if m.ID == memID && m.Active {
			t.Fatalf("expected memory active=false after toggle")
		}
	}
	rec = do(a, "POST", "/api/app/persona/memory/update", h, `{"id":"`+memID+`","active":true}`)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"ok":true`) {
		t.Fatalf("toggle memory on: %s", rec.Body.String())
	}

	// 2. 代表作文风克隆 + 自动写入偏好记忆
	rec = do(a, "POST", "/api/app/persona/learn-samples", h, `{"samples":["先说结论：我实测了 30 天 AI 写作工作流，真正提效的只有这 3 步：\n1. 先定人设记忆\n2. 再跑标题钩子\n3. 多平台差异化改写"],"applyToCard":true}`)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"learnedMemories"`) {
		t.Fatalf("learn-samples: %s", rec.Body.String())
	}

	// 3. 爆款标题 & 黄金前3秒钩子 PK
	rec = do(a, "POST", "/api/app/toolkit/hooks", h, `{"topic":"普通人用AI做自媒体提效","platform":"xiaohongshu"}`)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"titles"`) || !strings.Contains(rec.Body.String(), `"hooks"`) {
		t.Fatalf("toolkit hooks: %s", rec.Body.String())
	}

	// 4. 爆款拆解 & 同款骨架原创仿写
	rec = do(a, "POST", "/api/app/toolkit/teardown", h, `{"referenceText":"先说一个得罪同行的大实话：90%的人做小红书没流量，都是因为第一步就做错了。我总结了3个亲测有效的方法，建议先收藏！","myTopic":"职场人副业写作避坑","platform":"xiaohongshu"}`)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"structureSteps"`) || !strings.Contains(rec.Body.String(), `"rewrittenContent"`) {
		t.Fatalf("toolkit teardown: %s", rec.Body.String())
	}

	// 5. 7天不断更内容排期日历
	rec = do(a, "POST", "/api/app/toolkit/calendar", h, `{"niche":"AI效率与副业","platforms":["xiaohongshu","wechat"]}`)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"days"`) || !strings.Contains(rec.Body.String(), `"周一"`) {
		t.Fatalf("toolkit calendar: %s", rec.Body.String())
	}
}
