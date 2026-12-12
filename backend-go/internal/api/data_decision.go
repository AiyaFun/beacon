package api

import (
	"net/http"

	"iyunci.cn/beacon/internal/httpx"
)

// ── 决策质量（轮14-②）：对位 lib/insight/decision-quality.ts ──
// 推荐采纳率（来源 hot/competitor/advisor，采纳态 accepted/drafting/published/reviewed）
// 与智囊团采纳率分母只算已表态的；无样本给 null 不充数（不写 0%）。

var adoptedStates = map[string]bool{"accepted": true, "drafting": true, "published": true, "reviewed": true}

func pctOrNil(num, den int) any {
	if den <= 0 {
		return nil
	}
	return (num*100 + den/2) / den // Math.round 口径
}

func (a *App) dataDecision(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireAction(w, s, "content.view") {
		return
	}
	ds, ok := a.dataReadersStore(w)
	if !ok {
		return
	}
	ctx := r.Context()
	states, err := ds.DecisionTopics(ctx, s.AccountID)
	if err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
		return
	}
	adopted, rejected := 0, 0
	for _, st := range states {
		if adoptedStates[st] {
			adopted++
		}
		if st == "rejected" {
			rejected++
		}
	}
	advisor, err := ds.DecisionAdvisor(ctx, s.AccountID)
	if err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
		return
	}
	advAdopted, advRejected := 0, 0
	for _, b := range advisor {
		if b {
			advAdopted++
		} else {
			advRejected++
		}
	}
	proven, failed, reviewed, err := ds.DecisionAngles(ctx, s.WorkspaceID, s.AccountID)
	if err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
		return
	}
	httpx.JSON(w, 200, map[string]any{"ok": true,
		"recommendAdopted": adopted, "recommendRejected": rejected,
		"adoptRatePct":   pctOrNil(adopted, adopted+rejected),
		"advisorAdopted": advAdopted, "advisorRejected": advRejected,
		"advisorHitRatePct": pctOrNil(advAdopted, advAdopted+advRejected),
		"angleProven":       proven, "angleFailed": failed, "reviewed": reviewed})
}
