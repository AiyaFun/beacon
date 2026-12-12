package studio

import (
	"strings"
	"testing"
)

func TestBuildAccountText(t *testing.T) {
	empty := BuildAccountText(ContextData{StyleFingerprint: "{}"}, 0)
	if empty != "" {
		t.Fatalf("空上下文应为空: %q", empty)
	}
	text := BuildAccountText(ContextData{
		StyleFingerprint: `{"voice":["直白"],"format":["口播"],"topic":["本地生活"]}`,
		Materials: []ContextMaterial{
			{Type: "catchphrase", Content: "咱就说"},
			{Type: "story", Content: "去年开店被坑过一次"},
		},
		Memories: []string{"喜欢短句"},
	}, 0)
	for _, want := range []string{"风格指纹", "直白", "口播", "开店被坑", "口头禅", "咱就说", "长期记忆", "喜欢短句"} {
		if !strings.Contains(text, want) {
			t.Fatalf("缺 %q: %s", want, text)
		}
	}
	if BuildAccountText(ContextData{StyleFingerprint: "bad json"}, 0) != "" {
		t.Fatal("坏指纹应略过")
	}
	// 截断
	short := BuildAccountText(ContextData{Materials: []ContextMaterial{{Type: "story", Content: strings.Repeat("长", 900)}}}, 100)
	if len([]rune(short)) > 110 {
		t.Fatalf("应截断: %d", len([]rune(short)))
	}
}

func TestTidyDraft(t *testing.T) {
	in := "# 我的标题\n\n**重点**来了\n\n---\n\n[偏好记忆 · 1个月前] 喜欢短句\n\n【要点清单】\n- 一\n- 二\n"
	out := TidyDraft(in)
	if strings.Contains(out, "#") || strings.Contains(out, "**") || strings.Contains(out, "偏好记忆") || strings.Contains(out, "【要点清单】") {
		t.Fatalf("清洗不净: %q", out)
	}
	if !strings.Contains(out, "重点来了") || !strings.Contains(out, "我的标题") {
		t.Fatalf("内容丢失: %q", out)
	}
	// 首行【】是标题要留
	if got := TidyDraft("【1.2 元睡 2.5 小时】\n正文"); !strings.HasPrefix(got, "1.2 元睡 2.5 小时") {
		t.Fatalf("首行标题被误删: %q", got)
	}
}

func TestCheckFactDrift(t *testing.T) {
	if w := CheckFactDrift("销量 100 万", "卖了 100 万件"); w != "" {
		t.Fatalf("有出处不应告警: %s", w)
	}
	w := CheckFactDrift("只有标题", "涨了 328%，还多了 45 个店")
	if !strings.Contains(w, "328%") {
		t.Fatalf("应指出飘移数字: %s", w)
	}
	if w := CheckFactDrift("x", "没有数字"); w != "" {
		t.Fatalf("无数字不应告警: %s", w)
	}
}

func TestBuildSelectionText(t *testing.T) {
	if BuildSelectionText(nil, nil) != "" {
		t.Fatal("无选题应空")
	}
	got := BuildSelectionText(&DraftTopic{Rationale: "窗口期", SourceType: "advisor"}, &AdvisorOpinion{PersonaName: "外婆", Suggestion: "讲省电", Rationale: "天热"})
	if !strings.Contains(got, "窗口期") || !strings.Contains(got, "外婆") || !strings.Contains(got, "讲省电") {
		t.Fatalf("selection 文本不全: %s", got)
	}
	// 非 advisor 不拼意见
	got = BuildSelectionText(&DraftTopic{Rationale: "r", SourceType: "manual"}, &AdvisorOpinion{PersonaName: "外婆"})
	if strings.Contains(got, "外婆") {
		t.Fatal("非 advisor 不应拼意见")
	}
}
