package api

// D1 承接（轮7）：/hotlists 登录态在线 LLM 动作三件套，对位 TS
// actAnalyzeHotFit / actAdoptHotAngleAsTopic / actIngestHot。
// 分析走租户 LLM（advisor fn），无渠道或解析失败走启发式兜底并如实标 mocked=true；
// 采纳只认服务端签名凭证（HMAC 主密钥派生，与 TS signPayload 同算法），客户端改不了一个字。

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"iyunci.cn/beacon/internal/httpx"
	"iyunci.cn/beacon/internal/llm"
	"iyunci.cn/beacon/internal/secrets"
	"iyunci.cn/beacon/internal/store"
)

type hotFitAngle struct {
	Angle string `json:"angle"`
	Why   string `json:"why"`
}

type hotFitAnalysis struct {
	HotTitle   string        `json:"hotTitle"`
	Fit        int           `json:"fit"`
	Verdict    string        `json:"verdict"`
	Angles     []hotFitAngle `json:"angles"`
	Production []string      `json:"production"`
	Risk       string        `json:"risk"`
	Mocked     bool          `json:"mocked"`
}

func heuristicHotFit(hotTitle, niche string) hotFitAnalysis {
	n := niche
	if n == "" {
		n = "你的赛道"
	}
	return hotFitAnalysis{
		HotTitle: hotTitle, Fit: 62,
		Verdict: fmt.Sprintf("从「%s」视角二次解读这个热点，避开大众通稿角度。", n),
		Angles: []hotFitAngle{
			{Angle: "把热点迁移到你的专业场景", Why: fmt.Sprintf("用「%s」的经验重新解释这件事，做出别人给不了的增量", firstNonEmpty(niche, "你擅长的领域"))},
			{Angle: "反常识/唱反调切入", Why: "多数人跟风追热点，你给一个冷静或相反的判断更容易记住"},
			{Angle: "结合亲身经历", Why: "用你的真实故事把抽象热点落到具体可感，提升信任"},
		},
		Production: []string{"开头3秒点出你的独特角度，别复述新闻", "用一个你自己的例子支撑观点", "结尾抛一个引发评论的问题"},
		Risk:       "蹭社会热点注意不越界、不蹭悲剧流量；发布前过分平台合规检测。",
		Mocked:     true,
	}
}

func normalizeHotFit(raw string, hotTitle string) *hotFitAnalysis {
	var v struct {
		Fit        float64           `json:"fit"`
		Verdict    string            `json:"verdict"`
		Angles     []json.RawMessage `json:"angles"`
		Production []json.RawMessage `json:"production"`
		Risk       string            `json:"risk"`
	}
	// LLM 输出可能带围栏，parseLLMJSON 已在 topics 域用过同款收口
	parsed := parseLLMJSON(raw)
	if parsed == nil {
		return nil
	}
	b, _ := json.Marshal(parsed)
	if err := json.Unmarshal(b, &v); err != nil {
		return nil
	}
	out := &hotFitAnalysis{HotTitle: hotTitle, Verdict: strings.TrimSpace(v.Verdict), Risk: strings.TrimSpace(v.Risk)}
	out.Fit = int(v.Fit + 0.5)
	if out.Fit < 0 {
		out.Fit = 0
	}
	if out.Fit > 100 {
		out.Fit = 100
	}
	for _, am := range v.Angles {
		var a hotFitAngle
		if err := json.Unmarshal(am, &a); err == nil && strings.TrimSpace(a.Angle) != "" {
			out.Angles = append(out.Angles, a)
		}
	}
	for _, pm := range v.Production {
		var s string
		if err := json.Unmarshal(pm, &s); err == nil && strings.TrimSpace(s) != "" {
			out.Production = append(out.Production, s)
		}
	}
	if len(out.Angles) == 0 {
		return nil
	}
	if out.Verdict == "" {
		out.Verdict = "结合账号人设做差异化切入即可尝试。"
	}
	if out.Risk == "" {
		out.Risk = "发布前过一遍分平台合规检测。"
	}
	if len(out.Production) == 0 {
		out.Production = []string{"开头3秒点出你的独特角度，别复述新闻"}
	}
	return out
}

// ── 采纳凭证（与 TS lib/topic/adopt-token.ts 同形：base64url(payload).base64url(hmac)）──

type hotFitPayload struct {
	V         int           `json:"v"`
	AccountID string        `json:"accountId"`
	HotTitle  string        `json:"hotTitle"`
	Fit       int           `json:"fit"`
	Mocked    bool          `json:"mocked"`
	Angles    []hotFitAngle `json:"angles"`
	Exp       int64         `json:"exp"`
}

func (a *App) signHotFit(payload hotFitPayload) string {
	b, _ := json.Marshal(payload)
	body := base64.RawURLEncoding.EncodeToString(b)
	key, err := secrets.DeriveKey(a.Cfg.MasterKey, a.Cfg.IsProd())
	if err != nil {
		return ""
	}
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(body))
	return body + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func (a *App) verifyHotFit(token, accountID string) (*hotFitPayload, string) {
	invalid := "采纳凭证无效，请重新分析后再采纳"
	if token == "" || len(token) > 16*1024 {
		return nil, invalid
	}
	dot := strings.LastIndex(token, ".")
	if dot <= 0 {
		return nil, invalid
	}
	body, sig := token[:dot], token[dot+1:]
	key, err := secrets.DeriveKey(a.Cfg.MasterKey, a.Cfg.IsProd())
	if err != nil {
		return nil, invalid
	}
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(body))
	expect := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	if !hmac.Equal([]byte(expect), []byte(sig)) {
		return nil, invalid
	}
	raw, err := base64.RawURLEncoding.DecodeString(body)
	if err != nil {
		return nil, invalid
	}
	var p hotFitPayload
	if err := json.Unmarshal(raw, &p); err != nil || p.V != 1 || p.HotTitle == "" {
		return nil, invalid
	}
	if p.AccountID != accountID {
		return nil, "采纳凭证不属于当前账号"
	}
	if p.Exp < time.Now().Unix() {
		return nil, "分析结果已过期，请重新分析后再采纳"
	}
	return &p, ""
}

func (a *App) hotlistsAnalyze(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireAction(w, s, "topic.manage") {
		return
	}
	var body struct {
		HotTitle string `json:"hotTitle"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	title := strings.TrimSpace(body.HotTitle)
	if title == "" {
		setFail(w, "请选择或输入一个热点")
		return
	}
	if len([]rune(title)) > 200 {
		setFail(w, "热点标题过长（最多 200 字）")
		return
	}
	// 人设上下文（读得到就带，读不到走通用口径，不阻塞）
	niche := ""
	personaBlock := ""
	if acc, ok2 := a.Store.(interface {
		AccountForStudio(context.Context, string) (*store.StudioAccountRow, error)
	}); ok2 {
		if row, err := acc.AccountForStudio(r.Context(), s.AccountID); err == nil && row != nil {
			p := llm.ReadPersona(row.PersonaCard)
			niche = firstNonEmpty(p.Niche, p.Identity)
			personaBlock = llm.PersonaPromptBlock(p)
		}
	}
	analysis := heuristicHotFit(title, niche)
	if upstream, ready := a.llmGatewayFor(r.Context(), s); ready {
		system := "你是资深内容策划。判断一个实时热点是否适合这个账号来做，并给出「怎么结合」的具体方案。\n\n" +
			personaBlock +
			"\n\n严格输出 JSON：{\"fit\":0-100的整数,\"verdict\":\"一句话判断该不该做、怎么切\",\"angles\":[{\"angle\":\"结合切入角\",\"why\":\"为什么适合这个账号\"}]（2-4个）,\"production\":[\"制作建议\"]（2-4条）,\"risk\":\"合规或翻车风险提示\"}\n切入角必须结合账号人设做差异化，不要泛泛而谈；若热点与人设完全无关，fit 给低分并说明。"
		if raw, err := upstream.Complete(r.Context(), llm.Request{Fn: "advisor", Temperature: 0.6, JSON: true,
			Messages: []llm.Message{{Role: "system", Content: system}, {Role: "user", Content: "实时热点：" + title}}}); err == nil {
			if norm := normalizeHotFit(raw, title); norm != nil {
				norm.Mocked = false
				analysis = *norm
			}
		}
	}
	token := a.signHotFit(hotFitPayload{
		V: 1, AccountID: s.AccountID, HotTitle: analysis.HotTitle, Fit: analysis.Fit,
		Mocked: analysis.Mocked, Angles: analysis.Angles, Exp: time.Now().Add(24 * time.Hour).Unix(),
	})
	httpx.JSON(w, 200, map[string]any{"ok": true, "analysis": analysis, "adoptToken": token})
}

func cleanRunes(s string, max int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) > max {
		r = r[:max]
	}
	return string(r)
}

func (a *App) hotlistsAdopt(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireAction(w, s, "topic.manage") {
		return
	}
	var body struct {
		Token      string `json:"token"`
		AngleIndex int    `json:"angleIndex"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	payload, errMsg := a.verifyHotFit(body.Token, s.AccountID)
	if payload == nil {
		setFail(w, errMsg)
		return
	}
	if body.AngleIndex < 0 || body.AngleIndex >= len(payload.Angles) {
		setFail(w, "切入角度不存在")
		return
	}
	chosen := payload.Angles[body.AngleIndex]
	angle := cleanRunes(chosen.Angle, 200)
	if angle == "" {
		setFail(w, "切入角度不能为空")
		return
	}
	hotTitle := cleanRunes(payload.HotTitle, 200)
	why := cleanRunes(chosen.Why, 600)
	rs, ok := a.Store.(store.TopicsReadStore)
	if !ok {
		notMigrated(w, "topics read store")
		return
	}
	// 幂等：同账号同热点同角 5 分钟内重复采纳只留一条（对位 TS 去重窗口，先查后建的并发窗口已注明）
	if existingID, found, _ := rs.FindRecentHotAdopt(r.Context(), s.AccountID, hotTitle, angle, time.Now().Add(-5*time.Minute)); found {
		httpx.JSON(w, 200, map[string]any{"ok": true, "topicId": existingID, "duplicate": true})
		return
	}
	rationale := fmt.Sprintf("来自热点「%s」结合分析（契合度 %d 分）", hotTitle, payload.Fit)
	angleText := why
	if angleText == "" {
		angleText = angle
	}
	id, err := rs.CreateTopicFull(r.Context(), store.TopicFull{
		AccountID: s.AccountID, Title: angle, Angle: angleText, Rationale: &rationale,
		Scores: "{}", TotalScore: float64(payload.Fit), SourceType: "hot", SourceRef: &hotTitle,
		Queue: "today", State: "accepted", Mocked: payload.Mocked,
	})
	if err != nil {
		setFail(w, "采纳失败，请稍后重试")
		return
	}
	httpx.JSON(w, 200, map[string]any{"ok": true, "topicId": id})
}

// hotlistsIngest 对位 actIngestHot：触发采集+聚类。防双跑：仅 Go worker 闸开时可触发
// （与 automation run-now 同口径），且走 App 既有 Job 通道，不另起调度。
func (a *App) hotlistsIngest(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireAction(w, s, "topic.manage") {
		return
	}
	if os.Getenv("BEACON_GO_WORKER_ENABLED") != "1" {
		httpx.JSON(w, 501, map[string]any{"ok": false, "code": "not_migrated", "error": "采集触发闸未开：需 BEACON_GO_WORKER_ENABLED=1（防与调度双跑）"})
		return
	}
	detail, err := a.JobIngestHot(r.Context())
	if err != nil {
		setFail(w, "采集失败："+truncRunes(err.Error(), 160))
		return
	}
	clusterDetail, cerr := a.JobClusterTopics(r.Context())
	if cerr != nil {
		httpx.JSON(w, 200, map[string]any{"ok": true, "detail": detail, "clusterError": truncRunes(cerr.Error(), 160)})
		return
	}
	httpx.JSON(w, 200, map[string]any{"ok": true, "detail": detail, "cluster": clusterDetail})
}
