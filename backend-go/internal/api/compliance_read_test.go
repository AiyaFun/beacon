package api

import (
	"strings"
	"testing"

	"iyunci.cn/beacon/internal/store"
)

func TestComplianceSynthetic(t *testing.T) {
	a, mem := testApp(t)
	h := webSession(mem, "owner")
	tenant := "t1"
	mem.ComplianceWords = []store.ComplianceWordRow{
		{ID: "w1", Word: "最好", Tier: "legal", Action: "warn", Enabled: true},
		{ID: "w2", Word: "第一品牌", Tier: "legal", Action: "block", Enabled: true},
		{ID: "w3", Word: "内部词", Tier: "custom", Action: "warn", TenantID: &tenant, Enabled: true},
		{ID: "w4", Word: "停用词", Tier: "legal", Action: "block", Enabled: false},
	}
	mem.Drafts = []store.DraftRec{{ID: "d1", AccountID: "acc1", Title: "稿一"}}
	rec := do(a, "POST", "/api/app/compliance/check", h, `{"text":"我们是第一品牌，内部词测试","platform":"douyin","draftId":"d1"}`)
	if rec.Code != 200 {
		t.Fatalf("check: %d %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	for _, want := range []string{`"riskLevel":"block"`, `"redline":true`, "第一品牌", "内部词"} {
		if !strings.Contains(body, want) {
			t.Fatalf("check 缺 %s: %s", want, body)
		}
	}
	if strings.Contains(body, "最好") && strings.Index(body, "最好") > 0 {
		// 「最好」不在文本里不应命中
		if strings.Contains(body, `"word":"最好"`) {
			t.Fatalf("未出现词被命中: %s", body)
		}
	}
	// 命中且关联本人草稿 → 落历史一条
	if len(mem.ComplianceChecks) != 1 {
		t.Fatalf("检测历史应落 1 条, got %d", len(mem.ComplianceChecks))
	}
	// pass 不落历史
	rec = do(a, "POST", "/api/app/compliance/check", h, `{"text":"干干净净","platform":"douyin","draftId":"d1"}`)
	if !strings.Contains(rec.Body.String(), `"riskLevel":"pass"`) || len(mem.ComplianceChecks) != 1 {
		t.Fatalf("pass 口径: %s checks=%d", rec.Body.String(), len(mem.ComplianceChecks))
	}
	// 自定义词增删启停往返
	rec = do(a, "POST", "/api/app/compliance/words/add", h, `{"word":"新词","action":"block"}`)
	if rec.Code != 200 {
		t.Fatalf("add word: %d %s", rec.Code, rec.Body.String())
	}
	rec = do(a, "POST", "/api/app/compliance/check", h, `{"text":"含新词","platform":"douyin"}`)
	if !strings.Contains(rec.Body.String(), `"riskLevel":"block"`) {
		t.Fatalf("新词未生效: %s", rec.Body.String())
	}
	// 反馈提交与处理
	rec = do(a, "POST", "/api/app/compliance/feedback/submit", h, `{"word":"最好","tier":"legal","context":"语境","reason":"日常用语"}`)
	if rec.Code != 200 {
		t.Fatalf("feedback submit: %d %s", rec.Code, rec.Body.String())
	}
	rec = do(a, "GET", "/api/app/compliance/overview", h, "")
	body = rec.Body.String()
	for _, want := range []string{"日常用语", `"canCheck":true`, `"canResolve":true`, "新词"} {
		if !strings.Contains(body, want) {
			t.Fatalf("overview 缺 %s: %s", want, body)
		}
	}
	fbID := mem.ComplianceFeedback[0].ID
	rec = do(a, "POST", "/api/app/compliance/feedback/resolve", h, `{"id":"`+fbID+`","verdict":"accepted"}`)
	if rec.Code != 200 || mem.ComplianceFeedback[0].Status != "accepted" {
		t.Fatalf("feedback resolve: %d %s", rec.Code, rec.Body.String())
	}
	rec = do(a, "GET", "/app-spa/compliance", nil, "")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "compliance/check") {
		t.Fatalf("spa compliance: %d", rec.Code)
	}
}
