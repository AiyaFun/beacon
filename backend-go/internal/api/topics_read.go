package api

// topics 域读面（轮7）：对位 TS topics/page.tsx 全字段 + 四态计数 + 投票汇总。
// 作战卡（buildBattleCards）与来源就绪度（loadReadiness）未随迁，见卡点清单——不在读面里假造。

import (
	"encoding/json"
	"net/http"

	"iyunci.cn/beacon/internal/httpx"
	"iyunci.cn/beacon/internal/store"
)

var topicStateLabels = map[string]string{
	"recommended": "已推荐", "accepted": "已采纳", "rejected": "已拒绝", "candidate": "候选",
	"drafting": "创作中", "published": "已发布", "reviewed": "已复盘",
}

var topicSourceLabels = map[string]map[string]string{
	"hot":        {"name": "来自热点", "badge": "badge-red", "hint": "当前热榜在榜话题"},
	"competitor": {"name": "来自竞对", "badge": "badge-brand", "hint": "订阅竞对的高热作品"},
	"advisor":    {"name": "来自顾问", "badge": "badge-gray", "hint": "AI 顾问建议"},
	"manual":     {"name": "手动添加", "badge": "badge-gray", "hint": "手动创建"},
	"gap":        {"name": "抢跑窗口", "badge": "badge-green", "hint": "别的平台已爆、你的平台还没有"},
	"recycle":    {"name": "旧文翻新", "badge": "badge-gray", "hint": "自己验证过的内容回温"},
	"crossplat":  {"name": "跨平台补发", "badge": "badge-gray", "hint": "A 平台爆款未发 B 平台"},
	"evergreen":  {"name": "常青储备", "badge": "badge-green", "hint": "不依赖热点，何时做都成立"},
}

var topicQueueLabels = map[string]map[string]string{
	"today":     {"name": "今日突击", "desc": "有时间窗口，过期作废——今天不动手就没了"},
	"week":      {"name": "本周窗口", "desc": "有节奏但不紧急，适合排进本周产能"},
	"evergreen": {"name": "常青储备", "desc": "不依赖热点，什么时候做都成立；产能空档和没头绪时用"},
}

var topicDimensions = []string{"traffic", "personaFit", "cost", "monetization", "compliance", "differentiation"}

func (a *App) topicsListFull(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	rs, ok := a.Store.(store.TopicsReadStore)
	if !ok {
		notMigrated(w, "topics read store")
		return
	}
	ctx := r.Context()
	topics, err := rs.TopicsFullByAccount(ctx, s.AccountID)
	if err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
		return
	}
	counts := map[string]int{}
	ids := []string{}
	reserve := 0
	for _, t := range topics {
		counts[t.State]++
		ids = append(ids, t.ID)
		if t.Queue == "evergreen" && (t.State == "recommended" || t.State == "candidate") {
			reserve++
		}
	}
	memberCount, _ := rs.ActiveMemberCount(ctx, s.TenantID)
	voteBy := map[string]map[string]any{}
	if memberCount > 1 && len(ids) > 0 {
		votes, _ := rs.TopicVotesFor(ctx, ids)
		for _, id := range ids {
			voteBy[id] = map[string]any{"up": 0, "down": 0, "mine": nil}
		}
		for _, v := range votes {
			cur, ok := voteBy[v.TopicID]
			if !ok {
				continue
			}
			if v.Value == "down" {
				cur["down"] = cur["down"].(int) + 1
			} else {
				cur["up"] = cur["up"].(int) + 1
			}
			if v.MemberID == s.MemberID {
				if v.Value == "down" {
					cur["mine"] = "down"
				} else {
					cur["mine"] = "up"
				}
			}
		}
	}
	out := []map[string]any{}
	for _, t := range topics {
		scores := map[string]any{}
		if t.Scores != "" {
			_ = json.Unmarshal([]byte(t.Scores), &scores)
		}
		var votes any
		if v, ok := voteBy[t.ID]; ok {
			votes = v
		}
		out = append(out, map[string]any{
			"id": t.ID, "title": t.Title, "angle": t.Angle, "angleShape": t.AngleShape,
			"rationale": t.Rationale, "scores": scores, "totalScore": t.TotalScore,
			"sourceType": t.SourceType, "sourceRef": t.SourceRef, "queue": t.Queue,
			"evidence": t.Evidence, "windowHint": t.WindowHint, "blueSea": t.BlueSea,
			"state": t.State, "rejectReason": t.RejectReason, "isExploration": t.IsExploration,
			"mocked": t.Mocked, "degraded": t.Degraded, "createdAt": t.CreatedAt, "votes": votes,
		})
	}
	if out == nil {
		out = []map[string]any{}
	}
	httpx.JSON(w, 200, map[string]any{
		"ok": true, "topics": out, "counts": counts, "memberCount": memberCount,
		"evergreenReserve": reserve,
		"stateLabels":      topicStateLabels, "sourceLabels": topicSourceLabels,
		"queueLabels": topicQueueLabels, "dimensions": topicDimensions,
		"battleCards": nil, // 未随迁：竞对同题匹配+自身水位统计读面待移植，不假造
	})
}
