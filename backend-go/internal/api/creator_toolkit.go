package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"iyunci.cn/beacon/internal/httpx"
	"iyunci.cn/beacon/internal/llm"
	"iyunci.cn/beacon/internal/store"
)

// buildCreatorMemoryContext 读取创作者人设卡与已生效的长期记忆，拼成注入块供写作/标题钩子/拆解仿写/多平台改写共用。
func (a *App) buildCreatorMemoryContext(ctx context.Context, workspaceID, accountID string) (string, int) {
	rs, ok := a.Store.(store.PersonaReadStore)
	if !ok {
		return "", 0
	}
	var sb strings.Builder
	if rawCard, _, err := rs.AccountPersonaRaw(ctx, accountID); err == nil && rawCard != "" {
		card := parsePersonaCard(rawCard)
		parts := []string{}
		if card.Identity != "" {
			parts = append(parts, "身份："+card.Identity)
		}
		if card.Niche != "" {
			parts = append(parts, "赛道："+card.Niche)
		}
		if card.Audience != "" {
			parts = append(parts, "受众："+card.Audience)
		}
		if card.Tone != "" {
			parts = append(parts, "语气："+card.Tone)
		}
		if len(card.CantDo) > 0 {
			parts = append(parts, "红线不写："+strings.Join(card.CantDo, "；"))
		}
		if len(parts) > 0 {
			sb.WriteString("【账号人设】" + strings.Join(parts, "｜") + "\n")
		}
	}
	activeCount := 0
	if mems, err := rs.PersonaMemories(ctx, workspaceID, accountID); err == nil {
		var lines []string
		for _, m := range mems {
			if !m.Active || strings.TrimSpace(m.Content) == "" {
				continue
			}
			activeCount++
			if len(lines) < 8 {
				lines = append(lines, "- "+strings.TrimSpace(m.Content))
			}
		}
		if len(lines) > 0 {
			sb.WriteString("【创作者长期记忆与改稿偏好】\n" + strings.Join(lines, "\n") + "\n")
		}
	}
	return sb.String(), activeCount
}

// learnHumanDiffPreference 从「AI 上一版 vs 创作者人工终稿」自动提炼 1 条具体写作偏好写入长期记忆。
func (a *App) learnHumanDiffPreference(s *store.Session, prev, next string) {
	prev = strings.TrimSpace(prev)
	next = strings.TrimSpace(next)
	if prev == "" || next == "" || prev == next {
		return
	}
	pr, nr := []rune(prev), []rune(next)
	delta := len(nr) - len(pr)
	if delta > -15 && delta < 15 && len(nr) < 80 {
		return
	}
	ws, ok := a.Store.(store.PersonaWriteStore)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 18*time.Second)
	defer cancel()

	habit := ""
	if gw, res, ready := a.gatewayParts(ctx, s); ready {
		clipPrev, clipNext := prev, next
		if len(pr) > 900 {
			clipPrev = string(pr[:900])
		}
		if len(nr) > 900 {
			clipNext = string(nr[:900])
		}
		req := llm.Request{
			Fn: "chat", Temperature: 0.3, JSON: true,
			Messages: []llm.Message{
				{Role: "system", Content: "你是写作者偏好观察员。对比【修改前】与【作者终稿】，提炼出 1 条最具代表性、下次写稿可直接执行的作者写作偏好（20~55字，不要空话）。若无实质风格变化则 habit 留空。严格返回 JSON：{\"habit\":\"...\"}"},
				{Role: "user", Content: fmt.Sprintf("【修改前】\n%s\n\n【作者终稿】\n%s", clipPrev, clipNext)},
			},
		}
		if out, err := gw.Complete(ctx, s.TenantID, res, req, "chat"); err == nil && strings.TrimSpace(out.Text) != "" {
			var parsed struct {
				Habit string `json:"habit"`
			}
			if json.Unmarshal([]byte(stripJSONFence(out.Text)), &parsed) == nil {
				habit = strings.TrimSpace(parsed.Habit)
			}
		}
	}
	// 无模型渠道时的结构化启发式记忆提炼
	if habit == "" {
		prevParas := len(strings.Split(prev, "\n\n"))
		nextParas := len(strings.Split(next, "\n\n"))
		if delta <= -80 {
			habit = "改稿偏好删减冗余铺垫，保持精炼直奔主题"
		} else if nextParas >= prevParas+3 {
			habit = "偏好高频短段落与留白排版，降低长段阅读压力"
		} else if strings.Contains(next, "1.") || strings.Contains(next, "①") || strings.Contains(next, "- ") {
			if !strings.Contains(prev, "1.") && !strings.Contains(prev, "①") {
				habit = "偏好用序号清单拆解要点，增强干货获得感"
			}
		}
	}
	if habit == "" || len([]rune(habit)) > 200 {
		return
	}
	if id, err := ws.AddMemoryEntry(ctx, s.WorkspaceID, s.AccountID, "preference", habit, 0.78); err == nil && id != "" {
		a.embedMemoryByID(ctx, id, habit)
	}
}

// personaLearnSamples POST /api/app/persona/learn-samples
// 粘贴 1~3 篇代表作，15 秒克隆作者文风指纹并写入长期偏好记忆（自媒体冷启动神器）。
func (a *App) personaLearnSamples(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.personaGuard(w, r)
	if !ok {
		return
	}
	ws, ok := a.personaWriteStore(w)
	if !ok {
		return
	}
	var body struct {
		Samples     []string `json:"samples"`
		ApplyToCard bool     `json:"applyToCard"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		httpx.JSON(w, 400, map[string]any{"ok": false, "error": "参数格式不对"})
		return
	}
	var clean []string
	for _, sp := range body.Samples {
		sp = strings.TrimSpace(sp)
		if len([]rune(sp)) >= 30 {
			if rr := []rune(sp); len(rr) > 1800 {
				sp = string(rr[:1800])
			}
			clean = append(clean, sp)
		}
		if len(clean) >= 3 {
			break
		}
	}
	if len(clean) == 0 {
		httpx.JSON(w, 200, map[string]any{"ok": false, "error": "请至少粘贴 1 篇不少于 30 字的代表作或参考范文"})
		return
	}

	joined := strings.Join(clean, "\n\n--- 样文分隔 ---\n\n")
	sys := "你是资深自媒体主编与文风分析师。请分析作者粘贴的代表作，提炼其独特文风指纹与写作习惯，严格返回 JSON：{\"tone\":\"一句话概括语气与人设味道（25字内）\",\"voice\":[\"语感标签1\",\"语感标签2\",\"语感标签3\"],\"format\":[\"排版/结构特征1\",\"特征2\"],\"topic\":[\"擅长切入点1\",\"切入点2\"],\"memories\":[\"具体可执行的写作偏好记忆1（如：开头直接抛真实踩坑案例，不讲空泛定义）\",\"写作偏好记忆2\",\"写作偏好记忆3\"],\"taboos\":[\"作者明显回避的表达或雷区1\"]}"
	usr := "请分析以下代表作并提取文风 DNA：\n\n" + joined

	var parsed struct {
		Tone     string   `json:"tone"`
		Voice    []string `json:"voice"`
		Format   []string `json:"format"`
		Topic    []string `json:"topic"`
		Memories []string `json:"memories"`
		Taboos   []string `json:"taboos"`
	}
	raw, mocked, called := a.personaLLMComplete(r, s, "generation", sys, usr, 0.4)
	if !called || json.Unmarshal([]byte(stripJSONFence(raw)), &parsed) != nil || len(parsed.Memories) == 0 {
		mocked = true
		hasList := strings.Contains(joined, "1.") || strings.Contains(joined, "①") || strings.Contains(joined, "- ")
		hasFirstPerson := strings.Contains(joined, "我")
		parsed.Tone = "真诚实操、短句利落、重结论与案例"
		parsed.Voice = []string{"第一人称实测感", "少套话直给结论", "口语化接地气"}
		if hasList {
			parsed.Format = []string{"分点清单化拆解", "短段落高频换行"}
		} else {
			parsed.Format = []string{"故事引入+观点升华", "短句留白排版"}
		}
		parsed.Topic = []string{"实操避坑指南", "个人经验复盘"}
		parsed.Memories = []string{
			"偏好开门见山直接给核心结论，跳过冗长背景铺垫",
			"段落控制在 2-3 句以内，保持手机端阅读呼吸感",
		}
		if hasFirstPerson {
			parsed.Memories = append(parsed.Memories, "常用第一人称「我」分享亲身实测细节增强信任感")
		}
		if hasList {
			parsed.Memories = append(parsed.Memories, "习惯用清晰序号拆解步骤，让读者一眼抓住重点")
		}
	}

	// 写入 styleFingerprint
	toTags := func(arr []string) []map[string]any {
		out := []map[string]any{}
		for i, t := range arr {
			t = strings.TrimSpace(t)
			if t == "" || i >= 5 {
				continue
			}
			out = append(out, map[string]any{"tag": t, "score": 0.85, "count": len(clean)})
		}
		return out
	}
	fpMap := map[string]any{
		"voice":     toTags(parsed.Voice),
		"format":    toTags(parsed.Format),
		"topic":     toTags(parsed.Topic),
		"samples":   len(clean),
		"updatedAt": time.Now().UTC().Format(time.RFC3339),
	}
	if fpBytes, err := json.Marshal(fpMap); err == nil {
		_ = ws.SetStyleFingerprint(r.Context(), s.AccountID, string(fpBytes))
	}

	// 写入长期记忆
	savedMems := []string{}
	for _, mem := range parsed.Memories {
		mem = strings.TrimSpace(mem)
		if mem == "" || len([]rune(mem)) > 280 {
			continue
		}
		if id, err := ws.AddMemoryEntry(r.Context(), s.WorkspaceID, s.AccountID, "preference", mem, 0.88); err == nil && id != "" {
			a.embedMemoryByID(r.Context(), id, mem)
			savedMems = append(savedMems, mem)
		}
		if len(savedMems) >= 5 {
			break
		}
	}

	// 可选同步补全人设卡语气与禁忌
	if body.ApplyToCard {
		if rs, ok2 := a.Store.(store.PersonaReadStore); ok2 {
			if rawCard, _, err := rs.AccountPersonaRaw(r.Context(), s.AccountID); err == nil {
				card := parsePersonaCard(rawCard)
				if strings.TrimSpace(parsed.Tone) != "" {
					card.Tone = strings.TrimSpace(parsed.Tone)
				}
				for _, tb := range parsed.Taboos {
					tb = strings.TrimSpace(tb)
					if tb != "" && len(card.CantDo) < 8 {
						card.CantDo = append(card.CantDo, tb)
					}
				}
				if b, err := json.Marshal(card); err == nil {
					_, _ = ws.SavePersona(r.Context(), s.WorkspaceID, s.AccountID, s.MemberID, string(b), "文风克隆更新："+card.Tone)
				}
			}
		}
	}

	httpx.JSON(w, 200, map[string]any{
		"ok":              true,
		"mocked":          mocked,
		"tone":            parsed.Tone,
		"fingerprint":     fpMap,
		"learnedMemories": savedMems,
	})
}

// toolkitHooks POST /api/app/toolkit/hooks
// 自媒体每日必用 #1：6 大爆款公式标题 PK + 黄金前 3 秒开头钩子实验室（融合人设与长期记忆）。
func (a *App) toolkitHooks(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	var body struct {
		Topic    string `json:"topic"`
		Platform string `json:"platform"`
		Content  string `json:"content"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		httpx.JSON(w, 400, map[string]any{"ok": false, "error": "参数格式不对"})
		return
	}
	topic := strings.TrimSpace(body.Topic)
	content := strings.TrimSpace(body.Content)
	if topic == "" && content != "" {
		rr := []rune(content)
		if len(rr) > 40 {
			topic = string(rr[:40])
		} else {
			topic = content
		}
	}
	if topic == "" {
		httpx.JSON(w, 200, map[string]any{"ok": false, "error": "请输入主题、核心观点或草稿片段"})
		return
	}
	plat := strings.TrimSpace(body.Platform)
	if plat == "" {
		plat = "xiaohongshu"
	}
	platLabel := platformNameOf(plat)
	memCtx, memCount := a.buildCreatorMemoryContext(r.Context(), s.WorkspaceID, s.AccountID)

	type titleCand struct {
		Formula string `json:"formula"`
		Title   string `json:"title"`
		Score   int    `json:"score"`
		Why     string `json:"why"`
	}
	type hookCand struct {
		Style string `json:"style"`
		Hook  string `json:"hook"`
	}
	var parsed struct {
		Titles []titleCand `json:"titles"`
		Hooks  []hookCand  `json:"hooks"`
	}

	clipBody := content
	if rr := []rune(clipBody); len(rr) > 1000 {
		clipBody = string(rr[:1000])
	}
	sys := "你是顶级新媒体爆款标题与黄金前3秒钩子专家。请围绕用户主题与目标平台，结合创作者人设与长期记忆，产出 6 个不同爆款公式的高点击率标题（反常识冲突 / 数字清单干货 / 痛点情绪共鸣 / 真实踩坑复盘 / 悬念好奇缺口 / 人群精准点名）以及 3 段黄金开头钩子（前 3 秒抓人）。拒绝违规极限词。严格返回 JSON：{\"titles\":[{\"formula\":\"公式名\",\"title\":\"标题\",\"score\":92,\"why\":\"点击驱动力说明\"}],\"hooks\":[{\"style\":\"钩子类型\",\"hook\":\"前50-80字黄金开头\"}]}"
	usr := fmt.Sprintf("目标平台：%s (%s)\n核心主题：%s\n%s\n补充正文片段：%s", platLabel, plat, topic, memCtx, clipBody)

	raw, mocked, called := a.personaLLMComplete(r, s, "generation", sys, usr, 0.75)
	if !called || json.Unmarshal([]byte(stripJSONFence(raw)), &parsed) != nil || len(parsed.Titles) == 0 {
		mocked = true
		short := topic
		if rr := []rune(short); len(rr) > 14 {
			short = string(rr[:14])
		}
		parsed.Titles = []titleCand{
			{Formula: "反常识冲突", Title: fmt.Sprintf("别再死磕传统做法了！关于%s，90%%的人第一步就做反了", short), Score: 93, Why: "打破既有认知，激发读者点进来验证自己有没有踩坑"},
			{Formula: "数字干货清单", Title: fmt.Sprintf("实测 30 天总结：做好%s最管用的 3 个底层方法（建议收藏）", short), Score: 91, Why: "明确数字预期+实测背书，收藏率高"},
			{Formula: "痛点情绪共鸣", Title: fmt.Sprintf("明明很努力做%s却没结果？这 2 个隐形卡点太扎心了", short), Score: 89, Why: "精准戳中受众挫败感，引发评论共鸣"},
			{Formula: "真实踩坑复盘", Title: fmt.Sprintf("花了冤枉钱才悟透：%s千万别碰这 3 个坑", short), Score: 90, Why: "损失厌恶心理驱动高点击"},
			{Formula: "好奇心悬念", Title: fmt.Sprintf("同样是做%s，为什么高手从来不公开这一个细节？", short), Score: 87, Why: "制造信息缺口，拉高完读率"},
			{Formula: "人群精准点名", Title: fmt.Sprintf("给普通人的%s极简指南：不用硬扛，照着抄作业就行", short), Score: 88, Why: "降低行动门槛，精准吸引目标受众"},
		}
		parsed.Hooks = []hookCand{
			{Style: "黄金3秒反差开场", Hook: fmt.Sprintf("先说一个可能得罪同行的大实话：你在「%s」上花的 80%% 力气，其实都是在做无用功。今天不讲虚的，直接把我自己跑通的 3 步底牌摊开给你看。", short)},
			{Style: "真实故事切入", Hook: fmt.Sprintf("上周有个朋友深夜找我复盘「%s」，我只帮他改了一个小动作，三天后反馈完全不一样了。这个方法其实特别简单——", short)},
			{Style: "痛点直击清单", Hook: fmt.Sprintf("如果你现在正卡在「%s」不知道怎么破局，先停下来花 1 分钟看完这 3 条铁律，至少能帮你省下两个月弯路：", short)},
		}
	}

	httpx.JSON(w, 200, map[string]any{
		"ok":           true,
		"mocked":       mocked,
		"platform":     plat,
		"usedMemories": memCount,
		"titles":       parsed.Titles,
		"hooks":        parsed.Hooks,
	})
}

// toolkitTeardown POST /api/app/toolkit/teardown
// 自媒体每日必用 #2：爆款文章/脚本一键拆解骨架 + 结合自己主题与人设做 100% 原创同款结构仿写。
func (a *App) toolkitTeardown(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	var body struct {
		ReferenceText string `json:"referenceText"`
		MyTopic       string `json:"myTopic"`
		Platform      string `json:"platform"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		httpx.JSON(w, 400, map[string]any{"ok": false, "error": "参数格式不对"})
		return
	}
	ref := strings.TrimSpace(body.ReferenceText)
	if len([]rune(ref)) < 20 {
		httpx.JSON(w, 200, map[string]any{"ok": false, "error": "请先粘贴不少于 20 字的对标爆款文案或脚本"})
		return
	}
	if rr := []rune(ref); len(rr) > 2500 {
		ref = string(rr[:2500])
	}
	plat := strings.TrimSpace(body.Platform)
	if plat == "" {
		plat = "xiaohongshu"
	}
	myTopic := strings.TrimSpace(body.MyTopic)
	memCtx, memCount := a.buildCreatorMemoryContext(r.Context(), s.WorkspaceID, s.AccountID)

	var parsed struct {
		HookFormula        string   `json:"hookFormula"`
		StructureSteps     []string `json:"structureSteps"`
		EngagementTriggers []string `json:"engagementTriggers"`
		ReusablePatterns   []string `json:"reusablePatterns"`
		MemoryRule         string   `json:"memoryRule"`
		RewrittenTitle     string   `json:"rewrittenTitle"`
		RewrittenContent   string   `json:"rewrittenContent"`
		Tags               []string `json:"tags"`
	}

	sys := "你是顶级自媒体爆款拆解师与结构迁移总编。请先深度拆解对标爆款的底层结构（开头钩子公式、段落推进骨架、评论互动机关、可复用句式与一条可存入长期记忆的写作方法论），然后如果用户提供了【我的新主题】，用这套骨架结合创作者人设与记忆产出一篇 100% 原创、绝对不抄袭原句的新稿。严格返回 JSON：{\"hookFormula\":\"...\",\"structureSteps\":[\"第1段：...\",\"第2段：...\"],\"engagementTriggers\":[\"...\"],\"reusablePatterns\":[\"...\"],\"memoryRule\":\"一句话可复用结构法则（60字内）\",\"rewrittenTitle\":\"...\",\"rewrittenContent\":\"...\",\"tags\":[\"标签1\",\"标签2\"]}"
	topicLine := "（未填新主题，请围绕对标爆款同赛道延展一个新切入点示范原创仿写）"
	if myTopic != "" {
		topicLine = myTopic
	}
	usr := fmt.Sprintf("目标平台：%s (%s)\n我的新主题：%s\n%s\n【对标爆款原文】\n%s", platformNameOf(plat), plat, topicLine, memCtx, ref)

	raw, mocked, called := a.personaLLMComplete(r, s, "generation", sys, usr, 0.65)
	if !called || json.Unmarshal([]byte(stripJSONFence(raw)), &parsed) != nil || len(parsed.StructureSteps) == 0 {
		mocked = true
		t := myTopic
		if t == "" {
			t = "AI 时代个人高效创作"
		}
		parsed.HookFormula = "痛点反差切入 + 亲历背书 + 明确结果承诺"
		parsed.StructureSteps = []string{
			"第 1 步（黄金钩子）：用一句反直觉结论打破读者惯性认知",
			"第 2 步（痛点共情）：点出大多数人卡住的 1-2 个真实场景",
			"第 3 步（核心干货）：分 3 点给出可直接照做的具体动作",
			"第 4 步（互动收尾）：抛出二选一问题引导评论与收藏",
		}
		parsed.EngagementTriggers = []string{"清单体拉高收藏率", "结尾轻量提问降低评论门槛"}
		parsed.ReusablePatterns = []string{"先说结论：真正拉开差距的不是 X，而是 Y", "直接抄这 3 步，省去 80% 试错时间"}
		parsed.MemoryRule = "爆款结构偏好：反常识一句话开场 → 2句痛点共鸣 → 3条可执行清单 → 结尾互动提问"
		parsed.RewrittenTitle = fmt.Sprintf("💡 实测有效！做好「%s」我只留了这 3 个核心动作", t)
		parsed.RewrittenContent = fmt.Sprintf("先说结论：真正把「%s」跑通的人，靠的从来不是盲目堆时间，而是做对了关键顺序。\n\n很多人一上来就容易陷入两个误区：要么准备太久迟迟不发，要么照搬别人表面形式却漏了核心逻辑。\n\n我自己反复实测后，只保留了最管用的 3 步：\n1. 先定一个足够具体的细分问题，一次只讲透一件事；\n2. 开头前两句直接给结论或反差案例，不铺垫空话；\n3. 结尾留一个读者能马上用起来的检查清单。\n\n你目前在「%s」上最卡的一步是什么？评论区聊聊，我帮你一起顺一遍。", t, t)
		parsed.Tags = []string{t, "干货拆解", "实操方法论", "自媒体运营"}
	}

	httpx.JSON(w, 200, map[string]any{
		"ok":                 true,
		"mocked":             mocked,
		"usedMemories":       memCount,
		"hookFormula":        parsed.HookFormula,
		"structureSteps":     parsed.StructureSteps,
		"engagementTriggers": parsed.EngagementTriggers,
		"reusablePatterns":   parsed.ReusablePatterns,
		"memoryRule":         parsed.MemoryRule,
		"rewrittenTitle":     parsed.RewrittenTitle,
		"rewrittenContent":   parsed.RewrittenContent,
		"tags":               cleanAdaptTags(parsed.Tags, 8),
	})
}

// toolkitCalendar POST /api/app/toolkit/calendar
// 自媒体每日必用 #3：一周 7 天不断更内容排期矩阵（40% 流量破圈 + 40% 干货立人设 + 20% 故事信任转化）。
func (a *App) toolkitCalendar(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	var body struct {
		Niche     string   `json:"niche"`
		Goal      string   `json:"goal"`
		Platforms []string `json:"platforms"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)

	memCtx, memCount := a.buildCreatorMemoryContext(r.Context(), s.WorkspaceID, s.AccountID)
	niche := strings.TrimSpace(body.Niche)
	if niche == "" {
		if rs, ok2 := a.Store.(store.PersonaReadStore); ok2 {
			if rawCard, _, err := rs.AccountPersonaRaw(r.Context(), s.AccountID); err == nil {
				c := parsePersonaCard(rawCard)
				if c.Niche != "" {
					niche = c.Niche
				} else if c.Identity != "" {
					niche = c.Identity
				}
			}
		}
	}
	if niche == "" {
		niche = "知识干货与个人成长自媒体"
	}
	plats := body.Platforms
	if len(plats) == 0 {
		plats = []string{"xiaohongshu", "wechat", "douyin"}
	}
	goal := strings.TrimSpace(body.Goal)
	if goal == "" {
		goal = "涨粉破圈与建立专业信任感兼顾"
	}

	// 取最新 6 条账号候选/热榜选题融入排期
	var hotTitles []string
	if trs, ok2 := a.Store.(store.TopicsReadStore); ok2 {
		if tops, err := trs.TopicsFullByAccount(r.Context(), s.AccountID); err == nil {
			for _, h := range tops {
				if strings.TrimSpace(h.Title) != "" && len(hotTitles) < 6 {
					hotTitles = append(hotTitles, h.Title)
				}
			}
		}
	}

	type dayPlan struct {
		DayLabel string `json:"dayLabel"`
		Pillar   string `json:"pillar"`
		Platform string `json:"platform"`
		Title    string `json:"title"`
		Angle    string `json:"angle"`
		Hook     string `json:"hook"`
	}
	var parsed struct {
		Days []dayPlan `json:"days"`
	}

	sys := "你是资深自媒体 IP 操盘手。请为创作者规划未来 7 天不断更内容排期日历，遵循黄金配比（约 3 天流量破圈热点题 + 3 天深度干货立人设题 + 1 天真实故事/复盘信任转化题）。严格返回 JSON：{\"days\":[{\"dayLabel\":\"周一\",\"pillar\":\"流量破圈|干货人设|信任故事\",\"platform\":\"平台key\",\"title\":\"高点击选题标题\",\"angle\":\"切入角度与写法\",\"hook\":\"开头第一句钩子\"}]}，共 7 条。"
	usr := fmt.Sprintf("赛道/定位：%s\n本周目标：%s\n主力平台：%s\n近期参考热榜：%s\n%s", niche, goal, strings.Join(plats, "、"), strings.Join(hotTitles, "｜"), memCtx)

	raw, mocked, called := a.personaLLMComplete(r, s, "generation", sys, usr, 0.7)
	if !called || json.Unmarshal([]byte(stripJSONFence(raw)), &parsed) != nil || len(parsed.Days) == 0 {
		mocked = true
		pAt := func(i int) string { return plats[i%len(plats)] }
		parsed.Days = []dayPlan{
			{DayLabel: "周一", Pillar: "流量破圈", Platform: pAt(0), Title: fmt.Sprintf("新手做%s最容易踩的 3 个隐形坑（附自救清单）", niche), Angle: "用反常识避坑切入，拉高收藏与转发", Hook: "明明照着教程做却没效果？问题往往出在第一个动作。"},
			{DayLabel: "周二", Pillar: "干货人设", Platform: pAt(1), Title: fmt.Sprintf("把%s效率提升 3 倍的极简工作流拆解", niche), Angle: "完整展示你的实操步骤与工具配置，立住专业感", Hook: "今天把我自己每天在用的一套标准流程完整摊开。"},
			{DayLabel: "周三", Pillar: "流量破圈", Platform: pAt(2), Title: fmt.Sprintf("2026 年做%s，这 2 个新趋势正在悄悄淘汰旧打法", niche), Angle: "结合行业新变化给出判断，引发评论区讨论", Hook: "最近密集看了一圈同行数据，发现风向真的变了。"},
			{DayLabel: "周四", Pillar: "干货人设", Platform: pAt(0), Title: fmt.Sprintf("一页纸搞懂%s：给忙碌者的保姆级抄作业模板", niche), Angle: "高密度清单/模板输出，打造高收藏长尾资产", Hook: "不用到处找零散资料了，直接按这 4 步核对就行。"},
			{DayLabel: "周五", Pillar: "信任故事", Platform: pAt(1), Title: fmt.Sprintf("复盘我做%s走过最弯的一段路，以及后来做对了什么", niche), Angle: "真诚分享真实挫折与转折点，拉近与核心读者距离", Hook: "很多人只看到现在顺畅的结果，却不知道我前面推翻过三次。"},
			{DayLabel: "周六", Pillar: "流量破圈", Platform: pAt(2), Title: fmt.Sprintf("被问爆的%s高频问题，今天一次性讲大白话", niche), Angle: "评论区/私信真实痛点答疑，极易触发互动", Hook: "挑了最近大家私信问得最多的 3 个问题，今天不绕弯子直接答。"},
			{DayLabel: "周日", Pillar: "干货人设", Platform: pAt(0), Title: fmt.Sprintf("下周想在%s拿到正反馈？周日晚上先做好这 1 件事", niche), Angle: "轻量行动指南，陪伴感强、适合周末晚间阅读", Hook: "不用列一堆做不完的计划，下周只盯紧这一个关键指标就够了。"},
		}
	}

	httpx.JSON(w, 200, map[string]any{
		"ok":           true,
		"mocked":       mocked,
		"niche":        niche,
		"usedMemories": memCount,
		"days":         parsed.Days,
	})
}
