package api

import (
	"encoding/json"
	"math"
	"net/http"
	"strings"

	"iyunci.cn/beacon/internal/httpx"
	"iyunci.cn/beacon/internal/store"
)

// ── workflows 域 ──
// 已迁：模板 install/uninstall/create/delete/persona/export/import、enable-routine、ledger write/clear-seen、
// knowledge 三动作、preset save/toggle/delete、schedule create/set-model/toggle/delete/skip-today。
// 501 闸门：start/read-run（工作流/agent 执行引擎）、preset dispatch（agent 派活）、schedule run-now（同前）、
// health support-bundle 已迁（workflows_health.go）。

func (a *App) wfStore(w http.ResponseWriter) (store.WorkflowsStore, bool) {
	ss, ok := a.Store.(store.WorkflowsStore)
	if !ok {
		notMigrated(w, "workflows store")
		return nil, false
	}
	return ss, true
}

func wfFail(w http.ResponseWriter, msg string) {
	httpx.JSON(w, 200, map[string]any{"ok": false, "error": msg})
}

// normalizeProviderChoice 与 lib/llm/selectable 同口径。
func (a *App) normalizeProviderChoice(r *http.Request, ss store.WorkflowsStore, tenantID string, id *string) (*string, string) {
	v := ""
	if id != nil {
		v = strings.TrimSpace(*id)
	}
	if v == "" || v == "auto" {
		return nil, ""
	}
	if v == "platform" {
		if a.Cfg.Edition == "saas" || a.Cfg.Edition == "" {
			return &v, ""
		}
		return nil, "这个部署形态没有平台模型渠道"
	}
	ok, _ := ss.ProviderExists(r.Context(), tenantID, v)
	if !ok {
		return nil, "选的模型渠道不存在或已失效，去「接入与密钥」看一眼"
	}
	return &v, ""
}

// ── 模板 ──

func (a *App) wfInstall(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireAction(w, s, "content.create") {
		return
	}
	var body struct {
		TemplateID string `json:"templateId"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	ss, ok := a.wfStore(w)
	if !ok {
		return
	}
	t, _ := ss.TemplateVisible(r.Context(), s.TenantID, body.TemplateID, true)
	if t == nil {
		wfFail(w, "模板不存在")
		return
	}
	_ = ss.InstallTemplate(r.Context(), s.TenantID, body.TemplateID)
	httpx.JSON(w, 200, map[string]any{"ok": true})
}

func (a *App) wfUninstall(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireAction(w, s, "content.create") {
		return
	}
	var body struct {
		TemplateID string `json:"templateId"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	ss, ok := a.wfStore(w)
	if !ok {
		return
	}
	_ = ss.UninstallTemplate(r.Context(), s.TenantID, body.TemplateID)
	httpx.JSON(w, 200, map[string]any{"ok": true})
}

func (a *App) wfDelete(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireAction(w, s, "content.create") {
		return
	}
	var body struct {
		TemplateID string `json:"templateId"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	ss, ok := a.wfStore(w)
	if !ok {
		return
	}
	done, _ := ss.DeleteTemplate(r.Context(), s.TenantID, body.TemplateID)
	if !done {
		wfFail(w, "只能删除自己创建的模板")
		return
	}
	httpx.JSON(w, 200, map[string]any{"ok": true})
}

func (a *App) wfPersona(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireAction(w, s, "content.create") {
		return
	}
	var body struct {
		TemplateID string `json:"templateId"`
		Persona    string `json:"persona"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	ss, ok := a.wfStore(w)
	if !ok {
		return
	}
	t, _ := ss.GetTemplate(r.Context(), body.TemplateID)
	if t == nil {
		wfFail(w, "智能体不存在")
		return
	}
	if t.IsBuiltin || t.TenantID == nil || *t.TenantID != s.TenantID {
		wfFail(w, "内置智能体的职责由平台维护；想改成你团队的说法，先导出成自己的再改")
		return
	}
	_ = ss.SetTemplatePersona(r.Context(), body.TemplateID, truncRunes(strings.TrimSpace(body.Persona), 300))
	httpx.JSON(w, 200, map[string]any{"ok": true})
}

// agentConfig 归一（lib/agent/autonomous parseAgentConfig 口径：坏形状整段丢弃，不打回）
type botSkillRef struct {
	Slug string `json:"slug"`
	When string `json:"when"`
}
type botRoutine struct {
	Title    string `json:"title"`
	Goal     string `json:"goal"`
	AtHour   int    `json:"atHour"`
	Weekdays []int  `json:"weekdays,omitempty"`
}
type agentCfg struct {
	SystemPrompt    string        `json:"systemPrompt"`
	Tools           []string      `json:"tools"`
	CallBudget      *int          `json:"callBudget,omitempty"`
	DefaultAuthMode *string       `json:"defaultAuthMode,omitempty"`
	Skills          []botSkillRef `json:"skills,omitempty"`
	Routines        []botRoutine  `json:"routines,omitempty"`
}

func parseAgentCfg(raw any) agentCfg {
	out := agentCfg{SystemPrompt: "", Tools: []string{}}
	var m map[string]any
	switch v := raw.(type) {
	case nil:
		return out
	case string:
		if v == "" {
			return out
		}
		_ = json.Unmarshal([]byte(v), &m)
	case map[string]any:
		m = v
	default:
		b, _ := json.Marshal(v)
		_ = json.Unmarshal(b, &m)
	}
	if m == nil {
		return out
	}
	if sp, ok := m["systemPrompt"].(string); ok {
		out.SystemPrompt = truncRunes(sp, 4000)
	}
	if tools, ok := m["tools"].([]any); ok {
		for _, t := range tools {
			if ts, ok := t.(string); ok {
				out.Tools = append(out.Tools, ts)
			}
		}
	}
	if cb, ok := m["callBudget"].(float64); ok && cb > 0 {
		n := int(math.Floor(cb))
		out.CallBudget = &n
	}
	if dam, ok := m["defaultAuthMode"].(string); ok && (dam == "preauthorized" || dam == "unattended" || dam == "confirm_each") {
		out.DefaultAuthMode = &dam
	}
	if skills, ok := m["skills"].([]any); ok {
		for _, it := range skills {
			o, _ := it.(map[string]any)
			if o == nil {
				continue
			}
			slug, _ := o["slug"].(string)
			when, _ := o["when"].(string)
			slug = truncRunes(strings.TrimSpace(slug), 60)
			when = truncRunes(strings.TrimSpace(when), 160)
			if slug == "" || when == "" {
				continue
			}
			out.Skills = append(out.Skills, botSkillRef{slug, when})
			if len(out.Skills) >= 12 {
				break
			}
		}
		if len(out.Skills) == 0 {
			out.Skills = nil
		}
	}
	if routines, ok := m["routines"].([]any); ok {
		for _, it := range routines {
			o, _ := it.(map[string]any)
			if o == nil {
				continue
			}
			title, _ := o["title"].(string)
			goal, _ := o["goal"].(string)
			title = truncRunes(strings.TrimSpace(title), 60)
			goal = truncRunes(strings.TrimSpace(goal), 2000)
			ahF, ok := o["atHour"].(float64)
			ah := -1
			if ok && ahF == math.Floor(ahF) && ahF >= 0 && ahF <= 23 {
				ah = int(ahF)
			}
			if title == "" || goal == "" || ah < 0 {
				continue
			}
			rt := botRoutine{Title: title, Goal: goal, AtHour: ah}
			if wd, ok := o["weekdays"].([]any); ok {
				seen := map[int]bool{}
				for _, n := range wd {
					if f, ok := n.(float64); ok && f == math.Floor(f) && f >= 0 && f <= 6 && !seen[int(f)] {
						seen[int(f)] = true
						rt.Weekdays = append(rt.Weekdays, int(f))
					}
				}
				if len(rt.Weekdays) == 0 {
					rt.Weekdays = nil
				}
			}
			out.Routines = append(out.Routines, rt)
			if len(out.Routines) >= 3 {
				break
			}
		}
		if len(out.Routines) == 0 {
			out.Routines = nil
		}
	}
	return out
}

var wfPlatforms = map[string]bool{"douyin": true, "xiaohongshu": true, "wechat": true, "bilibili": true, "shipinhao": true, "x": true, "youtube": true, "tiktok": true, "weibo": true, "zhihu": true, "toutiao": true, "baijiahao": true, "kuaishou": true}

// validateSteps 移植 stepsSchema（判别联合 + 缺省值 + 未知键剥离）。返回归一后的步骤与第一条错误（path：message）。
func validateSteps(raw json.RawMessage) ([]any, string) {
	var arr []map[string]any
	if len(raw) == 0 || json.Unmarshal(raw, &arr) != nil {
		return nil, "步骤配置不对（第一步：格式错误）"
	}
	if len(arr) < 1 || len(arr) > 10 {
		return nil, "步骤配置不对（第一步：格式错误）"
	}
	intIn := func(o map[string]any, k string, min, max int, def *int) (int, bool) {
		v, present := o[k]
		if !present || v == nil {
			if def != nil {
				return *def, true
			}
			return 0, false
		}
		f, ok := v.(float64)
		if !ok || f != math.Floor(f) || int(f) < min || int(f) > max {
			return 0, false
		}
		return int(f), true
	}
	strIn := func(o map[string]any, k string, min, max int, required bool) (string, bool) {
		v, present := o[k]
		if !present || v == nil {
			return "", !required
		}
		sv, ok := v.(string)
		if !ok || len([]rune(sv)) < min || len([]rune(sv)) > max {
			return "", false
		}
		return sv, true
	}
	out := []any{}
	for i, o := range arr {
		kind, _ := o["kind"].(string)
		path := func(f string) string { return "步骤配置不对（" + itoa(i) + "." + f + "：格式错误）" }
		switch kind {
		case "topic":
			d := 6
			c, ok := intIn(o, "count", 1, 12, &d)
			if !ok {
				return nil, path("count")
			}
			out = append(out, map[string]any{"kind": "topic", "count": c})
		case "draft":
			m := map[string]any{"kind": "draft"}
			if v, present := o["platform"]; present && v != nil {
				sv, ok2 := v.(string)
				if !ok2 || !wfPlatforms[sv] {
					return nil, path("platform")
				}
				m["platform"] = sv
			}
			if sv, ok := strIn(o, "topicId", 0, 64, false); !ok {
				return nil, path("topicId")
			} else if sv != "" {
				m["topicId"] = sv
			}
			out = append(out, m)
		case "skill":
			sv, ok := strIn(o, "slug", 1, 64, true)
			if !ok {
				return nil, path("slug")
			}
			out = append(out, map[string]any{"kind": "skill", "slug": sv})
		case "cover", "notify":
			m := map[string]any{"kind": kind}
			for _, k := range []string{"styleKey", "specKey"} {
				if kind != "cover" {
					break
				}
				if sv, ok := strIn(o, k, 0, 40, false); !ok {
					return nil, path(k)
				} else if sv != "" {
					m[k] = sv
				}
			}
			if kind == "notify" {
				if sv, ok := strIn(o, "title", 0, 60, false); !ok {
					return nil, path("title")
				} else if sv != "" {
					m["title"] = sv
				}
			}
			out = append(out, m)
		case "illustration":
			d := 3
			c, ok := intIn(o, "count", 1, 6, &d)
			if !ok {
				return nil, path("count")
			}
			m := map[string]any{"kind": "illustration", "count": c}
			if sv, ok := strIn(o, "styleKey", 0, 40, false); !ok {
				return nil, path("styleKey")
			} else if sv != "" {
				m["styleKey"] = sv
			}
			out = append(out, m)
		case "publish":
			rawP, ok := o["platforms"].([]any)
			if !ok || len(rawP) < 1 || len(rawP) > 8 {
				return nil, path("platforms")
			}
			ps := []string{}
			for _, pv := range rawP {
				sv, ok2 := pv.(string)
				if !ok2 || !wfPlatforms[sv] {
					return nil, path("platforms")
				}
				ps = append(ps, sv)
			}
			out = append(out, map[string]any{"kind": "publish", "platforms": ps})
		case "analyze":
			sv, _ := o["target"].(string)
			if sv != "performance" && sv != "rivals" && sv != "readers" {
				return nil, path("target")
			}
			out = append(out, map[string]any{"kind": "analyze", "target": sv})
		case "handoff":
			bot, ok1 := strIn(o, "bot", 1, 64, true)
			goal, ok2 := strIn(o, "goal", 1, 1000, true)
			if !ok1 {
				return nil, path("bot")
			}
			if !ok2 {
				return nil, path("goal")
			}
			m := map[string]any{"kind": "handoff", "bot": bot, "goal": goal, "deliverable": "answer", "timeoutMinutes": 20}
			if dv, present := o["deliverable"]; present && dv != nil {
				sv, ok3 := dv.(string)
				if !ok3 || (sv != "answer" && sv != "topic" && sv != "draft" && sv != "publish_plan") {
					return nil, path("deliverable")
				}
				m["deliverable"] = sv
			}
			if _, present := o["maxCalls"]; present && o["maxCalls"] != nil {
				mc, ok3 := intIn(o, "maxCalls", 1, 60, nil)
				if !ok3 {
					return nil, path("maxCalls")
				}
				m["maxCalls"] = mc
			}
			if _, present := o["timeoutMinutes"]; present && o["timeoutMinutes"] != nil {
				tm, ok3 := intIn(o, "timeoutMinutes", 1, 60, nil)
				if !ok3 {
					return nil, path("timeoutMinutes")
				}
				m["timeoutMinutes"] = tm
			}
			out = append(out, m)
		default:
			return nil, path("kind")
		}
	}
	return out, ""
}

func itoa(i int) string {
	if i == 0 {
		return "0"
	}
	s := ""
	for i > 0 {
		s = string(rune('0'+i%10)) + s
		i /= 10
	}
	return s
}

type wfCreateInput struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Emoji       string          `json:"emoji"`
	Persona     string          `json:"persona"`
	Steps       json.RawMessage `json:"steps"`
	Requires    string          `json:"requires"`
	Mode        string          `json:"mode"`
	AgentConfig json.RawMessage `json:"agentConfig"`
	Category    string          `json:"category"`
}

func (a *App) createTemplateGo(r *http.Request, ss store.WorkflowsStore, s *store.Session, in wfCreateInput, fromImport bool) (string, string) {
	name := truncRunes(strings.TrimSpace(in.Name), 40)
	if name == "" {
		return "", "模板得有个名字"
	}
	if !fromImport && strings.TrimSpace(in.Persona) == "" {
		return "", "写一句职责说明（什么时候该派它上）——没写的话 AI 不会在对话里主动派它"
	}
	autonomous := in.Mode == "autonomous"
	var cfg *agentCfg
	stepsJSON := "[]"
	if autonomous {
		c := parseAgentCfg(in.AgentConfig)
		cfg = &c
		if len(c.Tools) == 0 && c.SystemPrompt == "" {
			return "", "自主型智能体至少要有一份工具白名单或一段人设"
		}
	} else {
		steps, errMsg := validateSteps(in.Steps)
		if errMsg != "" {
			return "", errMsg
		}
		b, _ := json.Marshal(steps)
		stepsJSON = string(b)
	}
	base := "t-" + truncRunes(s.TenantID, 6) + "-" + truncRunes(strings.Join(strings.Fields(name), "-"), 20)
	slug := base
	for i := 2; ; i++ {
		exists, _ := ss.SlugExists(r.Context(), slug)
		if !exists {
			break
		}
		if i > 50 {
			return "", "同名模板太多了，换个名字"
		}
		slug = base + "-" + itoa(i)
		if i == 50 {
			exists, _ := ss.SlugExists(r.Context(), slug)
			if exists {
				return "", "同名模板太多了，换个名字"
			}
		}
	}
	emoji := in.Emoji
	if emoji == "" {
		emoji = "🧩"
	}
	cat := in.Category
	if cat == "" {
		cat = "custom"
	}
	mode := "pipeline"
	var cfgJSON *string
	if autonomous {
		mode = "autonomous"
		b, _ := json.Marshal(cfg)
		sv := string(b)
		cfgJSON = &sv
	}
	tenant := s.TenantID
	member := s.MemberID
	id, err := ss.CreateTemplate(r.Context(), store.WfTemplateRec{
		TenantID: &tenant, Slug: slug, Name: name, Description: truncRunes(in.Description, 200),
		Persona: truncRunes(in.Persona, 300), Emoji: truncRunes(emoji, 4), Category: truncRunes(cat, 20),
		Steps: stepsJSON, Requires: truncRunes(in.Requires, 200), Mode: mode, AgentConfig: cfgJSON, CreatedBy: &member,
	})
	if err != nil {
		return "", "internal error"
	}
	return id, ""
}

func (a *App) wfCreate(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireAction(w, s, "content.create") {
		return
	}
	var in wfCreateInput
	_ = json.NewDecoder(r.Body).Decode(&in)
	ss, ok := a.wfStore(w)
	if !ok {
		return
	}
	id, errMsg := a.createTemplateGo(r, ss, s, in, false)
	if errMsg != "" {
		wfFail(w, errMsg)
		return
	}
	httpx.JSON(w, 200, map[string]any{"ok": true, "id": id})
}

func (a *App) wfExport(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	// 与 TS actExportWorkflow 一致：仅会话，不收 content.create。
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	var body struct {
		TemplateID string `json:"templateId"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	ss, ok := a.wfStore(w)
	if !ok {
		return
	}
	t, _ := ss.TemplateVisible(r.Context(), s.TenantID, body.TemplateID, false)
	if t == nil {
		wfFail(w, "模板不存在")
		return
	}
	autonomous := t.Mode == "autonomous"
	var stepsOut any = []any{}
	var cfgOut any
	if autonomous {
		var raw any
		if t.AgentConfig != nil {
			_ = json.Unmarshal([]byte(*t.AgentConfig), &raw)
		}
		c := parseAgentCfg(raw)
		cfgOut = c
	} else {
		steps, errMsg := validateSteps(json.RawMessage(t.Steps))
		if errMsg == "" {
			stepsOut = steps
		}
	}
	pack := map[string]any{
		"beaconWorkflow": 2, "name": t.Name, "description": t.Description, "persona": t.Persona,
		"requires": t.Requires, "emoji": t.Emoji, "category": t.Category,
		"mode":        map[bool]string{true: "autonomous", false: "pipeline"}[autonomous],
		"agentConfig": cfgOut, "steps": stepsOut,
	}
	b, _ := json.MarshalIndent(pack, "", "  ")
	httpx.JSON(w, 200, map[string]any{"ok": true, "json": string(b)})
}

func (a *App) wfImport(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireAction(w, s, "content.create") {
		return
	}
	var body struct {
		JSON string `json:"json"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	var data struct {
		BeaconWorkflow int             `json:"beaconWorkflow"`
		Name           string          `json:"name"`
		Description    string          `json:"description"`
		Persona        string          `json:"persona"`
		Requires       string          `json:"requires"`
		Emoji          string          `json:"emoji"`
		Category       string          `json:"category"`
		Steps          json.RawMessage `json:"steps"`
		Mode           string          `json:"mode"`
		AgentConfig    json.RawMessage `json:"agentConfig"`
	}
	if json.Unmarshal([]byte(body.JSON), &data) != nil {
		wfFail(w, "这不是一段合法的 JSON")
		return
	}
	if data.BeaconWorkflow != 1 && data.BeaconWorkflow != 2 {
		wfFail(w, "这不是烽火台的工作流模板（缺少版本标记）")
		return
	}
	if data.Name == "" {
		wfFail(w, "模板缺少名字")
		return
	}
	ss, ok := a.wfStore(w)
	if !ok {
		return
	}
	id, errMsg := a.createTemplateGo(r, ss, s, wfCreateInput{
		Name: data.Name, Description: data.Description, Persona: data.Persona, Emoji: data.Emoji,
		Category: data.Category, Steps: data.Steps, Requires: data.Requires, Mode: data.Mode, AgentConfig: data.AgentConfig,
	}, true)
	if errMsg != "" {
		wfFail(w, errMsg)
		return
	}
	httpx.JSON(w, 200, map[string]any{"ok": true, "id": id})
}
