package api

import (
	"strings"
	"testing"

	"iyunci.cn/beacon/internal/store"
)

// 合成验证（轮14-②）：决策质量分母与 null 口径。
func TestDecisionSynthetic(t *testing.T) {
	a, mem := testApp(t)
	h := webSession(mem, "owner")
	// 空样本：两个率都应为 null，不充数
	r := do(a, "GET", "/api/app/data/decision", h, "")
	if !strings.Contains(r.Body.String(), `"adoptRatePct":null`) || !strings.Contains(r.Body.String(), `"advisorHitRatePct":null`) {
		t.Fatalf("空样本应 null: %s", r.Body.String())
	}
	mem.TopicFulls = []store.TopicFull{
		{ID: "t1", AccountID: "acc1", SourceType: "hot", State: "accepted"},
		{ID: "t2", AccountID: "acc1", SourceType: "competitor", State: "published"},
		{ID: "t3", AccountID: "acc1", SourceType: "advisor", State: "rejected"},
		{ID: "t4", AccountID: "acc1", SourceType: "advisor", State: "proposed"},
		{ID: "t5", AccountID: "acc1", SourceType: "hot", State: "reviewed"},
		{ID: "t6", AccountID: "accX", SourceType: "hot", State: "accepted"},
	}
	mem.AdvisorAdoptedSeed = []bool{true, true, false}
	r2 := do(a, "GET", "/api/app/data/decision", h, "")
	body := r2.Body.String()
	// 采纳 3（accepted/published/reviewed）、拒 1 → 75；智囊 2/3 → 67
	if !strings.Contains(body, `"adoptRatePct":75`) || !strings.Contains(body, `"advisorHitRatePct":67`) || !strings.Contains(body, `"reviewed":1`) {
		t.Fatalf("决策口径: %s", body)
	}
}
