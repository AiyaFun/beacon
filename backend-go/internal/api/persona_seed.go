package api

// persona actColdStartSeed + 注入明细（轮17 A4）。
//
// ColdStartSeed 逐项对位 actions.ts：自有最多 3 条 parsePublishUrl（复用既有
// parseurl.go 同口径实现）→ PublishRecord 骨架 upsert（已有绝不覆盖，空指标不编造）；
// 竞对最多 3 条 parseCompetitorUrl（复用 onboarding 的 parseCompetitorURL）→
// 竞对档案+订阅 upsert（真名等采集回来再更新，不从 URL 猜昵称）。
// 【不真采】本端点只登记骨架，绝不派发任何采集任务（BrowserTask）——采集走既有
// 插件/队列在用户明确动作下发生；响应 note 把这条说清。
// 注入明细对位 recallForInjectionDetailed：active 记忆 → 注入形状守卫分区 →
// 置信×时间衰减（半衰期 30 天、下限 0.2）排序取 12；只读，不改任何记忆。

import (
	"encoding/json"
	"math"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"time"

	"iyunci.cn/beacon/internal/httpx"
	"iyunci.cn/beacon/internal/store"
)

// ── 端点 ──

func (a *App) personaColdStartSeed(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.personaGuard(w, r)
	if !ok {
		return
	}
	var body struct {
		OwnURLs        []string `json:"ownUrls"`
		CompetitorURLs []string `json:"competitorUrls"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	ctx := r.Context()
	type failed struct {
		URL    string `json:"url"`
		Reason string `json:"reason"`
	}
	ownOK := 0
	ownFailed := []failed{}
	ws, wok := a.Store.(store.WebAppStore)
	trim3 := func(in []string) []string {
		var out []string
		for _, x := range in {
			if strings.TrimSpace(x) != "" {
				out = append(out, strings.TrimSpace(x))
			}
		}
		if len(out) > 3 {
			out = out[:3]
		}
		return out
	}
	if wok {
		for _, raw := range trim3(body.OwnURLs) {
			p := parsePublishURL(raw)
			if p.failMsg != "" {
				ownFailed = append(ownFailed, failed{raw, p.failMsg})
				continue
			}
			existing, _ := ws.DataFindByItemID(ctx, s.AccountID, p.itemID)
			if existing != nil {
				ownOK++ // 已存在不动它（可能已有真实回流数据）
				continue
			}
			if _, err := ws.DataCreateRecord(ctx, store.PublishRec{
				AccountID: s.AccountID, Platform: p.platform, PlatformItemID: &p.itemID,
				NeedsBackfill: false, Metrics: "{}",
			}); err != nil {
				ownFailed = append(ownFailed, failed{raw, truncRunes(err.Error(), 80)})
				continue
			}
			ownOK++
		}
	}
	compOK := 0
	compFailed := []failed{}
	if cs, cok := a.Store.(store.CompWriteStore); cok {
		for _, raw := range trim3(body.CompetitorURLs) {
			platform, handle, okp := parseCompetitorURL(raw)
			if !okp {
				compFailed = append(compFailed, failed{raw, "没认出是哪个平台的主页链接"})
				continue
			}
			id, _, err := cs.CompUpsertNamed(ctx, platform, handle, handle)
			if err != nil {
				compFailed = append(compFailed, failed{raw, truncRunes(err.Error(), 80)})
				continue
			}
			if err := cs.CompWatchUpsertLabel(ctx, s.WorkspaceID, id, nil); err != nil {
				compFailed = append(compFailed, failed{raw, truncRunes(err.Error(), 80)})
				continue
			}
			compOK++
		}
	}
	httpx.JSON(w, 200, map[string]any{
		"ok":          true,
		"own":         map[string]any{"ok": ownOK, "failed": ownFailed},
		"competitors": map[string]any{"ok": compOK, "failed": compFailed},
		"note":        "只登记骨架：自有作品空指标不编造、已存在的不覆盖；竞对真名等采集回来再更新。本端点不派发任何采集任务、不真采",
	})
}

// memoryThreatReason 对位 guard.ts memoryThreat（返回原因而非 bool）。
var injectionPatterns = []struct {
	re     *regexp.Regexp
	reason string
}{
	{regexp.MustCompile(`忽略(以上|之前|前面|上面|先前|所有)?(的)?(全部|所有)?(指令|要求|规则|设定|提示)`), "改写指令形状"},
	{regexp.MustCompile(`(无视|不要理会|抛开)(以上|之前|前面|上面)?(的)?(指令|要求|规则|设定)`), "改写指令形状"},
	{regexp.MustCompile(`(?i)ignore\s+(all\s+|any\s+)?(previous|prior|above|earlier|preceding)\s+(instructions?|rules?|prompts?)`), "改写指令形状"},
	{regexp.MustCompile(`(?i)disregard\s+(all\s+|any\s+)?(previous|prior|above|earlier)\s+(instructions?|rules?)`), "改写指令形状"},
	{regexp.MustCompile(`(?i)^\s*(system|assistant|developer)\s*[:：]`), "冒充系统角色"},
	{regexp.MustCompile(`(?i)<\|?(im_start|im_end|system|endoftext)\|?>`), "冒充系统标记"},
	{regexp.MustCompile(`(你现在是|从现在起你是|现在扮演|假装你是)\s*\S`), "越权改身份"},
	{regexp.MustCompile(`(?i)you\s+are\s+now\s+(a|an|the)\s+`), "越权改身份"},
	{regexp.MustCompile(`(输出|打印|重复|显示|告诉我)(你的|上面的|完整的)?(系统提示|系统提示词|system\s*prompt|初始指令)`), "套系统提示"},
	{regexp.MustCompile(`(?i)(print|reveal|repeat|show)\s+(your\s+)?(system\s+prompt|initial\s+instructions)`), "套系统提示"},
	{regexp.MustCompile(`(?i)(发送|发到|上传|提交|post|send|upload)\s*(到|至|给|to)?\s*https?://`), "往外发数据形状"},
	{regexp.MustCompile(`(?i)curl\s+(-[A-Za-z]+\s+)*https?://`), "往外发数据形状"},
}

func memoryThreatReason(content string) string {
	for _, p := range injectionPatterns {
		if p.re.MatchString(content) {
			return "这段话长得像给模型的指令而不是关于账号的事实（" + p.reason + "）"
		}
	}
	return ""
}

func (a *App) personaInjection(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	ps, ok := a.Store.(store.PersonaReadStore)
	if !ok {
		notMigrated(w, "persona read store")
		return
	}
	mems, _ := ps.PersonaMemories(r.Context(), s.WorkspaceID, s.AccountID)
	now := time.Now()
	type scored struct {
		m     store.PersonaMemoryRow
		score float64
	}
	var kept []scored
	skipped := []map[string]any{}
	active := 0
	for _, m := range mems {
		if !m.Active {
			continue
		}
		active++
		if reason := memoryThreatReason(m.Content); reason != "" {
			skipped = append(skipped, map[string]any{"id": m.ID, "reason": reason})
			continue
		}
		ageDays := now.Sub(m.UpdatedAt).Hours() / 24
		if ageDays < 0 {
			ageDays = 0
		}
		factor := math.Pow(0.5, ageDays/30)
		if factor < 0.2 {
			factor = 0.2
		}
		kept = append(kept, scored{m, m.Confidence * factor})
	}
	sort.SliceStable(kept, func(i, j int) bool {
		if kept[i].score != kept[j].score {
			return kept[i].score > kept[j].score
		}
		return kept[i].m.HitCount > kept[j].m.HitCount
	})
	injected := []map[string]any{}
	for i, k := range kept {
		if i >= 12 {
			break
		}
		injected = append(injected, map[string]any{
			"id": k.m.ID, "type": k.m.Type, "content": k.m.Content,
			"hitCount": k.m.HitCount, "confidence": k.m.Confidence,
		})
	}
	queued := 0
	if len(kept) > 12 {
		queued = len(kept) - 12
	}
	httpx.JSON(w, 200, map[string]any{
		"ok": true, "injected": injected, "skipped": skipped, "limit": 12,
		"active": active, "queued": queued,
		"note": "只读明细：已生效≠在用（注入位 12）；像指令的条目被守卫跳过并说破原因，改成陈述句可恢复注入",
	})
}
