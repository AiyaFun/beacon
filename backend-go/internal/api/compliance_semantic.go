package api

import (
	"encoding/json"
	"net/http"
	"strings"

	"iyunci.cn/beacon/internal/httpx"
	"iyunci.cn/beacon/internal/llm"
	"iyunci.cn/beacon/internal/store"
)

// ── compliance 语义复检（轮15 组1）：对位 lib/compliance/semantic.ts llmSemanticReview
// + actions.ts 的 actCheck 语义段与 actRewriteSafe ──
// 走租户 LLM（fn=compliance）：无可用渠道时 semantic=null 并如实注明（不假判、
// 不拿词库结果冒充语义结论）；上游报错/JSON 解析失败 → hits 空（同 TS catch 口径）；
// 文案 <10 字不送审（MIN_TEXT_LENGTH）；已命中词去重后告诉模型不重复报。
// 语义 warn 可把 pass 抬到 warn（在落历史之前，同 TS 顺序）；改写 mock 态如实标。

type semanticHit struct {
	Snippet    string `json:"snippet"`
	Reason     string `json:"reason"`
	Action     string `json:"action"`
	Suggestion string `json:"suggestion"`
}

func parseSemanticHits(text string) []semanticHit {
	var raw []map[string]any
	if json.Unmarshal([]byte(text), &raw) != nil {
		return []semanticHit{}
	}
	out := []semanticHit{}
	for _, h := range raw {
		snippet, ok1 := h["snippet"].(string)
		reason, ok2 := h["reason"].(string)
		if !ok1 || !ok2 {
			continue
		}
		action := "suggest"
		if h["action"] == "warn" {
			action = "warn"
		}
		sug, _ := h["suggestion"].(string)
		out = append(out, semanticHit{Snippet: snippet, Reason: reason, Action: action, Suggestion: sug})
		if len(out) >= 10 {
			break
		}
	}
	return out
}

// semanticComplete 走租户渠道完成一次 fn=compliance 调用；ready=false 表示无渠道。
// 测试注入 llmUpstreamOverride 时 mocked 按「假上游」如实标 true。
func (a *App) semanticComplete(r *http.Request, s *store.Session, sys, usr string, temp float64, jsonMode bool) (string, bool, bool) {
	req := llm.Request{Fn: "compliance", Temperature: temp, JSON: jsonMode,
		Messages: []llm.Message{{Role: "system", Content: sys}, {Role: "user", Content: usr}}}
	if llmUpstreamOverride != nil {
		text, err := llmUpstreamOverride.Complete(r.Context(), req)
		if err != nil {
			return "", true, true
		}
		return text, true, true
	}
	gw, res, ok := a.gatewayParts(r.Context(), s)
	if !ok {
		return "", false, false
	}
	out, err := gw.Complete(r.Context(), s.TenantID, res, req, "compliance")
	if err != nil {
		return "", true, true
	}
	return out.Text, out.Mocked, true
}

func (a *App) semanticReview(r *http.Request, s *store.Session, text, platform string, dfaHits []wordHit) (hits []semanticHit, mocked bool, ready bool) {
	if len([]rune(text)) < 10 {
		return []semanticHit{}, false, true
	}
	seen := map[string]bool{}
	var dfaWords []string
	for _, h := range dfaHits {
		if !seen[h.Word] {
			seen[h.Word] = true
			dfaWords = append(dfaWords, h.Word)
		}
	}
	known := "无"
	if len(dfaWords) > 0 {
		known = strings.Join(dfaWords, "、")
	}
	sys := "你是内容合规语义审核引擎。任务：找出 DFA 词库匹配无法捕获的语义违规。\n\n重点排查：\n1. 变体极限词（\"第1\"\"No.1\"\"头牌\"\"断货王\"等变体）\n2. 隐含虚假承诺（\"亲测有效\"\"包你满意\"\"零风险\"）\n3. 诱导/紧迫性表达（\"限时\"\"最后X名\"\"不买就亏\"\"错过再等一年\"）\n4.「" + platformNameOf(platform) + "」平台特定违规（引流、私信、站外交易等）\n5. 行业夸大宣传（医疗/金融/教育领域的疗效/收益承诺）\n\n以下词语已被词库捕获，不要重复报告：" + known + "\n\n输出 JSON 数组，每个元素：\n{\"snippet\":\"原文问题片段\",\"reason\":\"违规原因(一句话)\",\"action\":\"warn或suggest\",\"suggestion\":\"建议改为\"}\n\n没有额外发现时输出 []。只报告真正有风险的，不过度解读日常用语。"
	usr := "目标平台：" + platformNameOf(platform) + "\n待审核文案：\n" + text
	out, mocked, ready := a.semanticComplete(r, s, sys, usr, 0.2, true)
	if !ready {
		return nil, false, false
	}
	return parseSemanticHits(out), mocked, true
}

func (a *App) complianceRewrite(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireAction(w, s, "content.create") {
		return
	}
	cs, ok := a.complianceStore(w)
	if !ok {
		return
	}
	var body struct {
		Text     string `json:"text"`
		Platform string `json:"platform"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	platform := body.Platform
	if platform == "" {
		platform = "douyin"
	}
	words, err := cs.ComplianceWordsForCheck(r.Context(), s.TenantID, platform)
	if err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "读取词库失败"})
		return
	}
	pre := scanWords(body.Text, words)
	seen := map[string]bool{}
	var hitWords []string
	for _, h := range pre {
		if !seen[h.Word] {
			seen[h.Word] = true
			hitWords = append(hitWords, h.Word)
		}
	}
	known := "（本地未命中，按语义再排查一遍）"
	if len(hitWords) > 0 {
		known = strings.Join(hitWords, "、")
	}
	sys := "你是内容合规改写助手。任务：在保持原意与语气的前提下，改写文案以规避「" + platformNameOf(platform) + "」平台的敏感词与违规表达。规则：\n1. 去掉或替换极限词、虚假承诺、导流违规、医疗金融夸大等表达。\n2. 保留原文的信息量和风格，只做最小必要改动。\n3. 直接输出改写后的正文，不要解释、不要加引号、不要 Markdown。"
	usr := "目标平台：" + platformNameOf(platform) + "\n已知命中的敏感词：" + known + "\n\n待改写文案：\n" + body.Text
	out, mocked, ready := a.semanticComplete(r, s, sys, usr, 0.4, false)
	if !ready {
		httpx.JSON(w, 501, map[string]any{"ok": false, "error": "未配置模型渠道：改写需要租户 LLM 渠道就绪（不假装改写）"})
		return
	}
	rewritten := strings.TrimSpace(out)
	if rewritten == "" {
		rewritten = body.Text
	}
	res := scanWords(rewritten, words)
	risk := "pass"
	redline := false
	for _, h := range res {
		if h.Action == "block" {
			risk = "block"
		} else if risk == "pass" {
			risk = "warn"
		}
		if h.Tier == "legal" && h.Action == "block" {
			redline = true
		}
	}
	httpx.JSON(w, 200, map[string]any{"ok": true, "rewritten": rewritten, "mocked": mocked,
		"check": map[string]any{"hits": res, "riskLevel": risk, "platform": platform, "redline": redline}})
}
