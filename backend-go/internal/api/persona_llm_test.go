package api

import (
	"strings"
	"testing"

	"iyunci.cn/beacon/internal/llm"
	"iyunci.cn/beacon/internal/store"
)

// 合成验证（轮16 组2）：冷启动两步降级链、风格分析落库、优化建议规则、保存预装。
func TestPersonaLLMSynthetic(t *testing.T) {
	a, mem := testApp(t)
	h := webSession(mem, "owner")
	defer func() { llmUpstreamOverride = nil }()

	// 短句 400
	r := do(a, "POST", "/api/app/persona/ask-questions", h, `{"sentence":"好"}`)
	if r.Code != 400 {
		t.Fatalf("短句应 400 得 %d", r.Code)
	}
	// 无渠道：固定五问 fallback（如实标，不假装 AI）
	llmUpstreamOverride = nil
	r = do(a, "POST", "/api/app/persona/ask-questions", h, `{"sentence":"我教职场人用AI做副业"}`)
	if !strings.Contains(r.Body.String(), `"fallback":true`) || !strings.Contains(r.Body.String(), "你打算持续输出什么内容？") {
		t.Fatalf("fallback 五问: %s", r.Body.String()[:min(300, len(r.Body.String()))])
	}
	// 假上游追问：白名单过滤（自创 key 丢弃）
	llmUpstreamOverride = &llm.FakeUpstream{CompleteText: `{"questions":[{"key":"what","question":"你具体卖什么课？","hint":"卖什么"},{"key":"who","question":"讲给谁听？","hint":"给谁"},{"key":"why","question":"凭什么是你？","hint":"凭什么"},{"key":"hack","question":"自创问题要丢","hint":"x"}]}`}
	r = do(a, "POST", "/api/app/persona/ask-questions", h, `{"sentence":"我教职场人用AI做副业"}`)
	if !strings.Contains(r.Body.String(), `"fallback":false`) || strings.Contains(r.Body.String(), "自创问题") {
		t.Fatalf("追问白名单: %s", r.Body.String()[:min(300, len(r.Body.String()))])
	}
	// 扩写：假上游合规 JSON → 草稿（不写库，交确认）
	llmUpstreamOverride = &llm.FakeUpstream{CompleteText: `{"identity":"教职场人用AI做副业的实操派","audience":"想搞副业的职场新人","valueProp":"自己接单验证过的方法","niche":"AI副业实操","tone":"像朋友聊天","canDo":["AI工具实操教程","接单复盘"],"cantDo":["不承诺收入","不碰荐股"],"platforms":["douyin","小红书"]}`}
	r = do(a, "POST", "/api/app/persona/expand", h, `{"sentence":"我教职场人用AI做副业","answers":[{"key":"what","question":"卖什么","answer":"AI接单教程","skipped":false}]}`)
	if !strings.Contains(r.Body.String(), `"degraded":false`) || !strings.Contains(r.Body.String(), "xiaohongshu") {
		t.Fatalf("扩写: %s", r.Body.String()[:min(400, len(r.Body.String()))])
	}
	// 扩写乱码 → 本地草稿 degraded（只搬原话）
	llmUpstreamOverride = &llm.FakeUpstream{CompleteText: `不是JSON`}
	r = do(a, "POST", "/api/app/persona/expand", h, `{"sentence":"我教职场人用AI做副业","answers":[{"key":"who","question":"给谁","answer":"职场新人","skipped":false}]}`)
	if !strings.Contains(r.Body.String(), `"degraded":true`) || !strings.Contains(r.Body.String(), "职场新人") {
		t.Fatalf("本地草稿: %s", r.Body.String()[:min(400, len(r.Body.String()))])
	}
	// 风格分析：样本不足 400；无渠道 501
	mem.Drafts = []store.DraftRec{{ID: "d1", AccountID: "acc1", Title: "稿一", Platform: "douyin", Status: "editing"}, {ID: "d2", AccountID: "acc1", Title: "稿二", Platform: "douyin", Status: "editing"}}
	mem.Versions = map[string][]store.VersionRec{
		"d1": {{Seq: 1, AuthorType: "human", Content: "这是一段足够长的正文样本，用来提取风格特征，口语化表达。"}},
		"d2": {{Seq: 1, AuthorType: "human", Content: "第二段足够长的正文样本，继续口语化地讲实操步骤和清单。"}},
	}
	llmUpstreamOverride = nil
	r = do(a, "POST", "/api/app/persona/analyze-style", h, `{}`)
	if r.Code != 501 {
		t.Fatalf("无渠道应 501 得 %d %s", r.Code, r.Body.String()[:min(200, len(r.Body.String()))])
	}
	llmUpstreamOverride = &llm.FakeUpstream{CompleteText: `{"voice":[{"tag":"口语化","score":0.9}],"format":[{"tag":"清单体","score":0.8}]}`}
	if mem.AgentData == nil {
		mem.AgentData = &store.AgentDataState{StudioAccounts: map[string]store.StudioAccountRow{"acc1": {ID: "acc1", PersonaCard: "{}", StyleFingerprint: "{}"}}}
	} else if mem.AgentData.StudioAccounts == nil {
		mem.AgentData.StudioAccounts = map[string]store.StudioAccountRow{"acc1": {ID: "acc1", PersonaCard: "{}", StyleFingerprint: "{}"}}
	}
	r = do(a, "POST", "/api/app/persona/analyze-style", h, `{}`)
	if !strings.Contains(r.Body.String(), "口语化") {
		t.Fatalf("风格分析: %s", r.Body.String()[:min(300, len(r.Body.String()))])
	}
	if fp := mem.AgentData.StudioAccounts["acc1"].StyleFingerprint; !strings.Contains(fp, "清单体") {
		t.Fatalf("指纹应落库: %s", fp)
	}
	// 优化：确定性卫生 + 向量闸门如实（Memory 无记忆 → 最优文案）
	r = do(a, "POST", "/api/app/persona/optimize", h, `{}`)
	if !strings.Contains(r.Body.String(), "记忆已是最优") || !strings.Contains(r.Body.String(), "BEACON_EMBED") {
		t.Fatalf("optimize: %s", r.Body.String()[:min(300, len(r.Body.String()))])
	}
	// 保存预装：全局技能（douyin 非 visual）+ 内置模板各一份时首次保存装上
	mem.Skills = []store.ContentSkillRec{{ID: "sk1", Slug: "s1", Name: "抖音技能", Platform: "douyin", Category: "text", Enabled: true}}
	mem.WfTemplates = []store.WfTemplateRec{{ID: "wf1", Slug: "w1", Name: "内置模板", IsBuiltin: true, Enabled: true}}
	r = do(a, "POST", "/api/app/persona/save", h, `{"card":{"identity":"定位","audience":"新人","valueProp":"方法","niche":"AI副业","tone":"朋友","canDo":["教程"],"cantDo":["不承诺收入"],"platforms":["douyin"]}}`)
	if !strings.Contains(r.Body.String(), `"skills":1`) || !strings.Contains(r.Body.String(), `"workflows":1`) {
		t.Fatalf("预装: %s", r.Body.String()[:min(400, len(r.Body.String()))])
	}
	// 再次保存不重复装（已有安装）
	r = do(a, "POST", "/api/app/persona/save", h, `{"card":{"identity":"定位","audience":"新人","valueProp":"方法","niche":"AI副业","tone":"朋友","canDo":["教程"],"cantDo":["不承诺收入"],"platforms":["douyin"]}}`)
	if !strings.Contains(r.Body.String(), `"skills":0`) {
		t.Fatalf("二次保存不应再装: %s", r.Body.String()[:min(300, len(r.Body.String()))])
	}
}
