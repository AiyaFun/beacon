package api

import (
	"strings"
	"testing"

	"iyunci.cn/beacon/internal/llm"
	"iyunci.cn/beacon/internal/store"
)

func TestTopicsRescoreSynthetic(t *testing.T) {
	a, mem := testApp(t)
	h := webSession(mem, "owner")
	mem.TopicFulls = append(mem.TopicFulls, store.TopicFull{
		ID: "tp1", AccountID: "acc1", Title: "空调省电实测", Angle: "旧角度", Scores: "{}",
		TotalScore: 75, SourceType: "advisor", State: "recommended", Degraded: true, Mocked: true,
	})
	// 无渠道闸门：不改分
	code, b := postJSON(a, h, "/api/app/topics/rescore", `{"topicId":"tp1"}`)
	if code != 200 || !strings.Contains(b, "未配置模型渠道") || mem.TopicFulls[0].TotalScore != 75 {
		t.Fatalf("无渠道: %d %s", code, b)
	}
	// 不存在的选题
	if _, b := postJSON(a, h, "/api/app/topics/rescore", `{"topicId":"nope"}`); !strings.Contains(b, "选题不存在或不属于当前账号") {
		t.Fatalf("404口径: %s", b)
	}
	// 假上游精排 → 六维落库 + 读面回读
	llmUpstreamOverride = &llm.FakeUpstream{CompleteText: `{"relevant":true,"angleShape":"list","angle":"用一周电费单做清单体实测","scores":{"traffic":80,"personaFit":90,"cost":70,"monetization":60,"compliance":95,"differentiation":85},"rationale":"贴合账号基线"}`}
	defer func() { llmUpstreamOverride = nil }()
	code, b = postJSON(a, h, "/api/app/topics/rescore", `{"topicId":"tp1"}`)
	if code != 200 || !strings.Contains(b, `"ok":true`) || !strings.Contains(b, `"persisted":true`) {
		t.Fatalf("rescore: %d %s", code, b)
	}
	tp := mem.TopicFulls[0]
	// total = 80*.25+90*.25+85*.2+60*.15+95*.1+70*.05 = 20+22.5+17+9+9.5+3.5 = 81.5 → 82
	if tp.TotalScore != 82 || tp.AngleShape == nil || *tp.AngleShape != "list" || !strings.Contains(tp.Scores, `"personaFit":90`) {
		t.Fatalf("落库: %+v", tp)
	}
	// 读面回读一致
	rec := do(a, "GET", "/api/app/topics", h, "")
	if !strings.Contains(rec.Body.String(), `"totalScore":82`) {
		t.Fatalf("回读: %s", rec.Body.String()[:400])
	}
	// relevant=false → angleShape 落 null
	llmUpstreamOverride = &llm.FakeUpstream{CompleteText: `{"relevant":false,"angleShape":"list","angle":"硬凑角度","scores":{"traffic":10,"personaFit":5,"cost":50,"monetization":10,"compliance":80,"differentiation":10},"rationale":"与账号无关"}`}
	if code, b := postJSON(a, h, "/api/app/topics/rescore", `{"topicId":"tp1"}`); code != 200 || !strings.Contains(b, `"ok":true`) {
		t.Fatalf("relevant=false: %d %s", code, b)
	}
	if mem.TopicFulls[0].AngleShape != nil {
		t.Fatalf("relevant=false 形状应落 null: %+v", mem.TopicFulls[0].AngleShape)
	}
	// 坏输出 → 默认分 + 降级注记
	llmUpstreamOverride = &llm.FakeUpstream{CompleteText: `不是JSON`}
	if _, b := postJSON(a, h, "/api/app/topics/rescore", `{"topicId":"tp1"}`); !strings.Contains(b, `"stillDegraded":true`) {
		t.Fatalf("默认分: %s", b)
	}
	if mem.TopicFulls[0].Rationale == nil || !strings.Contains(*mem.TopicFulls[0].Rationale, "默认分：AI 返回异常") {
		t.Fatalf("rationale 注记: %+v", mem.TopicFulls[0].Rationale)
	}
	// viewer 403（topic.manage 无）
	mem.Sessions["tokV17"] = store.Session{MemberID: "mv", TenantID: "t1", WorkspaceID: "ws1", AccountID: "acc1", Role: "viewer"}
	if code, _ := postJSON(a, map[string]string{"Cookie": "beacon_session=tokV17"}, "/api/app/topics/rescore", `{"topicId":"tp1"}`); code != 403 {
		t.Fatalf("viewer: %d", code)
	}
}
