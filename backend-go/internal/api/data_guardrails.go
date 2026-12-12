package api

import (
	"net/http"
	"strings"
	"time"
	"unicode"

	"iyunci.cn/beacon/internal/httpx"
)

// ── 安全线两条（轮14-③）：对位 lib/insight/guardrails.ts ──
// 撞题率：近 14 天选题 vs 本工作区已订阅竞对近 30 天作品，2-gram Jaccard ≥0.34 记撞；
// 选题 <5 / 无订阅 / 竞对作品 <10 → insufficient 不出数。
// 合规误报率：近 30 天 accepted 误报反馈 ÷ 合规命中词次（min 封顶）；
// 零命中 → insufficient（0/0 不显示成 0%）。

const clashThreshold = 0.34

func textShingles(text string) map[string]bool {
	cleaned := strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) || strings.ContainsRune("、,，。/·|", r) {
			return -1
		}
		return unicode.ToLower(r)
	}, text)
	rs := []rune(cleaned)
	out := map[string]bool{}
	for i := 0; i+1 < len(rs); i++ {
		out[string(rs[i:i+2])] = true
	}
	return out
}

func jaccard(a, b map[string]bool) float64 {
	if len(a) == 0 || len(b) == 0 {
		return 0
	}
	inter := 0
	for x := range a {
		if b[x] {
			inter++
		}
	}
	return float64(inter) / float64(len(a)+len(b)-inter)
}

type guardrailValue struct {
	State  string `json:"state"`
	Pct    *int   `json:"pct,omitempty"`
	Sample int    `json:"sample,omitempty"`
	Note   string `json:"note"`
}

func topicClashRate(topicTitles, rivalTitles []string, subs int) guardrailValue {
	if len(topicTitles) < 5 {
		return guardrailValue{State: "insufficient", Note: "近 14 天推荐不足 5 条，样本太小不出数"}
	}
	if subs == 0 {
		return guardrailValue{State: "insufficient", Note: "还没订阅竞对，无从比较（去竞对监控加几个号）"}
	}
	if len(rivalTitles) < 10 {
		return guardrailValue{State: "insufficient", Note: "竞对近 30 天作品不足 10 条，先多采一些再看"}
	}
	rivalShingles := make([]map[string]bool, len(rivalTitles))
	for i, t := range rivalTitles {
		rivalShingles[i] = textShingles(t)
	}
	clashed := 0
	for _, title := range topicTitles {
		ts := textShingles(title)
		for _, rs := range rivalShingles {
			if jaccard(ts, rs) >= clashThreshold {
				clashed++
				break
			}
		}
	}
	pct := (clashed*100 + len(topicTitles)/2) / len(topicTitles)
	return guardrailValue{State: "ok", Pct: &pct, Sample: len(topicTitles),
		Note: itoa(clashed) + "/" + itoa(len(topicTitles)) + " 条与竞对近作高度相似 · 目标 <30%"}
}

func complianceFPRate(hits, feedback int) guardrailValue {
	if hits == 0 {
		return guardrailValue{State: "insufficient", Note: "近 30 天没有合规命中记录，暂无从统计"}
	}
	if feedback > hits {
		feedback = hits
	}
	pct := (feedback*100 + hits/2) / hits
	return guardrailValue{State: "ok", Pct: &pct, Sample: hits,
		Note: itoa(feedback) + " 条被判定为误报 / " + itoa(hits) + " 次命中 · 越低越好"}
}

func (a *App) dataGuardrails(w http.ResponseWriter, r *http.Request, _ map[string]string) {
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
	now := time.Now()
	topics, err := ds.ClashTopics(ctx, s.AccountID, now.Add(-14*24*time.Hour))
	if err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
		return
	}
	rivals, subs, err := ds.ClashRivalTitles(ctx, s.WorkspaceID, now.Add(-30*24*time.Hour))
	if err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
		return
	}
	hits, feedback, err := ds.ComplianceHitCount(ctx, s.TenantID, now.Add(-30*24*time.Hour))
	if err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
		return
	}
	httpx.JSON(w, 200, map[string]any{"ok": true,
		"clash": topicClashRate(topics, rivals, subs), "falsePositive": complianceFPRate(hits, feedback),
		"note": "撞题率量的是本工作区选题与已订阅竞对近作的相似（非平台级同质化）；误报率分母是命中词次"})
}
