package api

// persona 域读面（轮9）：对位 TS persona/page.tsx。
// 人设卡解析/完善度与 lib/persona.ts 同口径；风格指纹与 lib/style.ts readFingerprint 同口径。
// 写面（保存人设、记忆增删改、版本回滚、冷启动追问/扩写、风格分析、记忆优化建议）
// 是 TS server action，Go 会话侧未迁，SPA 只读并如实标注；注入明细（recallForInjectionDetailed）未迁。

import (
	"encoding/json"
	"net/http"

	"iyunci.cn/beacon/internal/httpx"
	"iyunci.cn/beacon/internal/store"
)

type personaCard struct {
	Identity   string   `json:"identity"`
	Audience   string   `json:"audience"`
	ValueProp  string   `json:"valueProp"`
	CanDo      []string `json:"canDo"`
	CantDo     []string `json:"cantDo"`
	Tone       string   `json:"tone"`
	Platforms  []string `json:"platforms"`
	Niche      string   `json:"niche,omitempty"`
	CoverStyle string   `json:"coverStyle,omitempty"`
	CoverFont  string   `json:"coverFont,omitempty"`
}

// parsePersonaCard 对位 readPersona：非对象/坏 JSON 回退完整空卡，字段永远齐全。
func parsePersonaCard(raw string) personaCard {
	card := personaCard{CanDo: []string{}, CantDo: []string{}, Platforms: []string{}}
	var parsed map[string]json.RawMessage
	if raw == "" || json.Unmarshal([]byte(raw), &parsed) != nil || parsed == nil {
		return card
	}
	// 先解到结构体（未知字段忽略），再保证数组非 nil
	var tmp personaCard
	if err := json.Unmarshal([]byte(raw), &tmp); err != nil {
		return card
	}
	if tmp.CanDo == nil {
		tmp.CanDo = []string{}
	}
	if tmp.CantDo == nil {
		tmp.CantDo = []string{}
	}
	if tmp.Platforms == nil {
		tmp.Platforms = []string{}
	}
	return tmp
}

func personaCompleteness(c personaCard) int {
	filled := 0
	for _, f := range []string{c.Identity, c.Audience, c.ValueProp, c.Tone, c.Niche} {
		if len(trimSpace(f)) > 0 {
			filled++
		}
	}
	bonus := 0
	if len(c.CanDo) > 0 {
		bonus++
	}
	if len(c.CantDo) > 0 {
		bonus++
	}
	if len(c.Platforms) > 0 {
		bonus++
	}
	return ((filled+bonus)*100 + 4) / 8 // 对位 TS Math.round(x/8*100)
}

func trimSpace(s string) string {
	b := []byte(s)
	i, j := 0, len(b)
	for i < j && (b[i] == ' ' || b[i] == '\t' || b[i] == '\n' || b[i] == '\r') {
		i++
	}
	for j > i && (b[j-1] == ' ' || b[j-1] == '\t' || b[j-1] == '\n' || b[j-1] == '\r') {
		j--
	}
	return string(b[i:j])
}

// fingerprintLayer 对位 normalizeLayer：字符串→{tag,0.5,1}，对象取 tag/score/count。
func fingerprintLayer(v any) []any {
	out := []any{}
	arr, ok := v.([]any)
	if !ok {
		return out
	}
	for _, it := range arr {
		if s, ok := it.(string); ok {
			out = append(out, map[string]any{"tag": s, "score": 0.5, "count": 1})
			continue
		}
		if obj, ok := it.(map[string]any); ok {
			tag, ok := obj["tag"].(string)
			if !ok {
				continue
			}
			score, count := 0.5, 1.0
			if sv, ok := obj["score"].(float64); ok {
				score = sv
			}
			if cv, ok := obj["count"].(float64); ok {
				count = cv
			}
			out = append(out, map[string]any{"tag": tag, "score": score, "count": int(count)})
		}
	}
	return out
}

var memoryTypeLabels = map[string]map[string]string{
	"persona":     {"name": "人设记忆", "desc": "我是谁"},
	"preference":  {"name": "偏好记忆", "desc": "改稿与拒绝透露的口味"},
	"performance": {"name": "绩效记忆", "desc": "哪类内容数据好"},
	"fact":        {"name": "事实记忆", "desc": "行业知识与粉丝画像"},
}

func (a *App) personaOverview(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	ps, ok := a.Store.(store.PersonaReadStore)
	if !ok {
		notMigrated(w, "persona read store")
		return
	}
	ctx := r.Context()
	cardRaw, fpRaw, _ := ps.AccountPersonaRaw(ctx, s.AccountID)
	card := parsePersonaCard(cardRaw)
	blank := trimSpace(card.Identity) == "" && trimSpace(card.Audience) == "" && trimSpace(card.ValueProp) == ""

	var fp map[string]any
	_ = json.Unmarshal([]byte(fpRaw), &fp)
	if fp == nil {
		fp = map[string]any{}
	}
	fingerprint := map[string]any{
		"voice": fingerprintLayer(fp["voice"]), "format": fingerprintLayer(fp["format"]), "topic": fingerprintLayer(fp["topic"]),
	}

	versions, _ := ps.PersonaVersions(ctx, s.AccountID, 20)
	versionList := []any{}
	for _, v := range versions {
		versionList = append(versionList, map[string]any{
			"id": v.ID, "version": v.Version, "editedBy": v.EditedBy, "createdAt": v.CreatedAt,
			"card": parsePersonaCard(v.Snapshot),
		})
	}

	memories, _ := ps.PersonaMemories(ctx, s.WorkspaceID, s.AccountID)
	memList := []any{}
	for _, m := range memories {
		lbl := memoryTypeLabels[m.Type]
		memList = append(memList, map[string]any{
			"id": m.ID, "type": m.Type, "typeLabel": lbl["name"], "content": m.Content,
			"accountId": m.AccountID, "shared": m.AccountID == nil, "confidence": m.Confidence,
			"hitCount": m.HitCount, "active": m.Active, "createdAt": m.CreatedAt,
		})
	}

	accounts, _ := ps.WorkspaceAccountsWithCounts(ctx, s.WorkspaceID)
	accList := []any{}
	for _, acc := range accounts {
		accList = append(accList, map[string]any{
			"id": acc.ID, "name": acc.Name, "platform": acc.Platform, "platformLabel": platformNameOf(acc.Platform),
			"status": acc.Status, "drafts": acc.Drafts, "records": acc.Records, "current": acc.ID == s.AccountID,
		})
	}

	states, drafts, records, materials, _ := ps.PersonaStats(ctx, s.AccountID)

	httpx.JSON(w, 200, map[string]any{
		"ok": true, "card": card, "blank": blank, "completeness": personaCompleteness(card),
		"fingerprint": fingerprint, "versions": versionList, "memories": memList,
		"memoryTypes": memoryTypeLabels, "accounts": accList,
		"stats":        map[string]any{"topicStates": states, "drafts": drafts, "records": records, "materials": materials},
		"unmigrated":   []string{"记忆向量补算已接 BEACON_EMBED_*（轮21：未配如实跳过、配了按同表口径补算；语义召回已接 advisor，注入明细仍为置信口径展示）"},
		"migratedNote": "注入明细（/api/app/persona/injection）与冷启动贴链接样单（/api/app/persona/coldstart-seed，只登记不真采）已迁（轮17 A4）",
	})
}
