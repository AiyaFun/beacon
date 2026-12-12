package api

// compliance 域（轮10）：对位 TS compliance/page.tsx + actions.ts。
// 检测为本地词库扫描（口径同 engine.checkText）+ LLM 语义复检（轮15，无渠道 semantic=null 明示不假判）。
// 写面接会话端点：自定义词增/删/启停、误报反馈提交/处理、命中落检测历史——
// 规则与 TS 一致：只在命中且关联本人草稿时落 ComplianceCheck，旁路失败不挡检测结果。

import (
	"encoding/json"
	"net/http"
	"strings"

	"iyunci.cn/beacon/internal/httpx"
	"iyunci.cn/beacon/internal/store"
)

var complianceTiers = []struct{ Key, Name, Desc string }{
	{"legal", "法律红线", "广告法、AIGC 标识等法定红线"},
	{"platform", "平台规范", "各平台社区规范"},
	{"industry", "行业规则", "医疗、金融等高风险行业"},
	{"custom", "自定义", "本租户自定义拦截与放行"},
}

func (a *App) complianceStore(w http.ResponseWriter) (store.ComplianceStore, bool) {
	ss, ok := a.Store.(store.ComplianceStore)
	if !ok {
		notMigrated(w, "compliance store")
		return nil, false
	}
	return ss, true
}

func (a *App) complianceOverview(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	cs, ok := a.complianceStore(w)
	if !ok {
		return
	}
	ctx := r.Context()
	words, _ := cs.ComplianceWordsVisible(ctx, s.TenantID)
	byTier := map[string][]any{}
	counts := map[string]int{}
	customWords := []any{}
	for _, wd := range words {
		counts[wd.Tier]++
		byTier[wd.Tier] = append(byTier[wd.Tier], map[string]any{
			"id": wd.ID, "word": wd.Word, "tier": wd.Tier, "action": wd.Action, "platform": wd.Platform,
			"suggestion": wd.Suggestion, "enabled": wd.Enabled,
		})
		if wd.Tier == "custom" {
			customWords = append(customWords, map[string]any{
				"id": wd.ID, "word": wd.Word, "action": wd.Action, "platform": wd.Platform,
				"suggestion": wd.Suggestion, "enabled": wd.Enabled, "createdAt": wd.CreatedAt,
			})
		}
	}
	tiers := []any{}
	for _, t := range complianceTiers {
		list := byTier[t.Key]
		if list == nil {
			list = []any{}
		}
		tiers = append(tiers, map[string]any{"key": t.Key, "name": t.Name, "desc": t.Desc, "count": counts[t.Key], "words": list})
	}
	drafts, _ := cs.WorkspaceDraftOptions(ctx, s.WorkspaceID, 10)
	draftList := []any{}
	for _, d := range drafts {
		draftList = append(draftList, map[string]any{"id": d.ID, "title": d.Title, "content": d.Content})
	}
	feedback, _ := cs.ComplianceFeedbackList(ctx, s.TenantID, 20)
	fbList := []any{}
	for _, f := range feedback {
		fbList = append(fbList, map[string]any{
			"id": f.ID, "word": f.Word, "tier": f.Tier, "context": f.Context, "reason": f.Reason,
			"status": f.Status, "resolvedAt": f.ResolvedAt, "createdAt": f.CreatedAt,
		})
	}
	httpx.JSON(w, 200, map[string]any{
		"ok": true, "tiers": tiers, "customWords": customWords, "drafts": draftList, "feedback": fbList,
		"canCheck": canRole(s.Role, "compliance.check"), "canResolve": canRole(s.Role, "compliance.resolve"),
		"unmigrated": []string{},
	})
}

type wordHit struct {
	Word       string  `json:"word"`
	Tier       string  `json:"tier"`
	Action     string  `json:"action"`
	Start      int     `json:"start"`
	End        int     `json:"end"`
	Suggestion *string `json:"suggestion,omitempty"`
	Platform   *string `json:"platform,omitempty"`
}

// scanWords 子串扫描（对位 engine.scan 的最长逐位推进：每个起点沿词表逐字匹配，命中即记）。
func scanWords(text string, words []store.ComplianceWordRow) []wordHit {
	hits := []wordHit{}
	runes := []rune(text)
	// 按词长降序保证同起点先记长词（与 DFA 逐字推进到词尾记一次的可见结果一致口径）
	sorted := append([]store.ComplianceWordRow{}, words...)
	for i := 0; i < len(sorted); i++ {
		for j := i + 1; j < len(sorted); j++ {
			if len([]rune(sorted[j].Word)) > len([]rune(sorted[i].Word)) {
				sorted[i], sorted[j] = sorted[j], sorted[i]
			}
		}
	}
	for i := 0; i < len(runes); i++ {
		for _, wd := range sorted {
			wr := []rune(wd.Word)
			if len(wr) == 0 || i+len(wr) > len(runes) {
				continue
			}
			match := true
			for k, ch := range wr {
				if runes[i+k] != ch {
					match = false
					break
				}
			}
			if match {
				hits = append(hits, wordHit{Word: wd.Word, Tier: wd.Tier, Action: wd.Action, Start: i, End: i + len(wr), Suggestion: wd.Suggestion, Platform: wd.Platform})
			}
		}
	}
	return hits
}

func (a *App) complianceCheck(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireAction(w, s, "compliance.check") {
		return
	}
	cs, ok := a.complianceStore(w)
	if !ok {
		return
	}
	var body struct {
		Text     string `json:"text"`
		Platform string `json:"platform"`
		DraftID  string `json:"draftId"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	platform := body.Platform
	if platform == "" {
		platform = "douyin"
	}
	if strings.TrimSpace(body.Text) == "" {
		httpx.JSON(w, 200, map[string]any{"ok": true, "hits": []wordHit{}, "riskLevel": "pass", "platform": platform, "redline": false, "semantic": nil})
		return
	}
	words, err := cs.ComplianceWordsForCheck(r.Context(), s.TenantID, platform)
	if err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "读取词库失败"})
		return
	}
	hits := scanWords(body.Text, words)
	risk := "pass"
	redline := false
	for _, h := range hits {
		if h.Action == "block" {
			risk = "block"
		} else if risk == "pass" {
			risk = "warn"
		}
		if h.Tier == "legal" && h.Action == "block" {
			redline = true
		}
	}
	// 语义复检（轮15）：无渠道 semantic=null 如实注明；语义 warn 可把 pass 抬到 warn（落历史之前，同 TS）
	semHits, semMocked, semReady := a.semanticReview(r, s, body.Text, platform, hits)
	var semantic any
	if semReady {
		if risk == "pass" {
			for _, h := range semHits {
				if h.Action == "warn" {
					risk = "warn"
				}
			}
		}
		semantic = map[string]any{"hits": semHits, "mocked": semMocked}
	}
	// 落历史：只在命中且关联本人草稿时（同 TS 两条口径）；旁路失败不挡结果
	if body.DraftID != "" && (risk != "pass" || redline) {
		if owned, err := cs.DraftOwnedBy(r.Context(), s.AccountID, body.DraftID); err == nil && owned {
			hitsJSON, _ := json.Marshal(hits)
			lvl := risk
			if redline {
				lvl = "block"
			}
			_ = cs.ComplianceCheckCreate(r.Context(), body.DraftID, platform, string(hitsJSON), lvl)
		}
	}
	httpx.JSON(w, 200, map[string]any{"ok": true, "hits": hits, "riskLevel": risk, "platform": platform, "redline": redline, "semantic": semantic})
}

func (a *App) complianceWordAdd(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireAction(w, s, "compliance.check") {
		return
	}
	cs, ok := a.complianceStore(w)
	if !ok {
		return
	}
	var body struct {
		Word       string  `json:"word"`
		Action     string  `json:"action"`
		Platform   *string `json:"platform"`
		Suggestion *string `json:"suggestion"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	if strings.TrimSpace(body.Word) == "" {
		httpx.JSON(w, 400, map[string]any{"ok": false, "error": "词不能为空"})
		return
	}
	if body.Action != "block" && body.Action != "warn" && body.Action != "suggest" {
		body.Action = "warn"
	}
	id, err := cs.ComplianceWordAdd(r.Context(), s.TenantID, strings.TrimSpace(body.Word), body.Action, body.Platform, body.Suggestion)
	if err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "添加失败"})
		return
	}
	httpx.JSON(w, 200, map[string]any{"ok": true, "id": id})
}

func (a *App) complianceWordRemove(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireAction(w, s, "compliance.check") {
		return
	}
	cs, ok := a.complianceStore(w)
	if !ok {
		return
	}
	var body struct {
		ID string `json:"id"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	done, _ := cs.ComplianceWordRemove(r.Context(), s.TenantID, body.ID)
	if !done {
		httpx.JSON(w, 404, map[string]any{"ok": false, "error": "词不存在或不属于本租户"})
		return
	}
	httpx.JSON(w, 200, map[string]any{"ok": true})
}

func (a *App) complianceWordToggle(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireAction(w, s, "compliance.check") {
		return
	}
	cs, ok := a.complianceStore(w)
	if !ok {
		return
	}
	var body struct {
		ID string `json:"id"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	done, enabled, _ := cs.ComplianceWordToggle(r.Context(), s.TenantID, body.ID)
	if !done {
		httpx.JSON(w, 404, map[string]any{"ok": false, "error": "词不存在或不属于本租户"})
		return
	}
	httpx.JSON(w, 200, map[string]any{"ok": true, "enabled": enabled})
}

func (a *App) complianceFeedbackSubmit(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	cs, ok := a.complianceStore(w)
	if !ok {
		return
	}
	var body struct {
		Word, Tier, Context, Reason string
	}
	// 字段名按 JSON 小写首字母映射（Go 默认对导出字段大小写不敏感匹配）
	_ = json.NewDecoder(r.Body).Decode(&body)
	if strings.TrimSpace(body.Word) == "" || strings.TrimSpace(body.Reason) == "" {
		httpx.JSON(w, 400, map[string]any{"ok": false, "error": "词与反馈原因不能为空"})
		return
	}
	id, err := cs.ComplianceFeedbackSubmit(r.Context(), s.TenantID, body.Word, body.Tier, body.Context, body.Reason)
	if err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "提交失败"})
		return
	}
	httpx.JSON(w, 200, map[string]any{"ok": true, "id": id})
}

func (a *App) complianceFeedbackResolve(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireAction(w, s, "compliance.resolve") {
		return
	}
	cs, ok := a.complianceStore(w)
	if !ok {
		return
	}
	var body struct {
		ID      string `json:"id"`
		Verdict string `json:"verdict"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	if body.Verdict != "accepted" && body.Verdict != "rejected" {
		httpx.JSON(w, 400, map[string]any{"ok": false, "error": "处理结论不对"})
		return
	}
	done, _ := cs.ComplianceFeedbackResolve(r.Context(), s.TenantID, body.ID, body.Verdict)
	if !done {
		httpx.JSON(w, 404, map[string]any{"ok": false, "error": "反馈不存在"})
		return
	}
	httpx.JSON(w, 200, map[string]any{"ok": true})
}
