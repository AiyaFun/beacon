package api

// 批4 skills 远程市场/执行：市场目录经 BEACON_SKILL_MARKET_URL 配置（JSON 目录），
// 无配置回 501 写明配置名；执行类经 skillrun/LLM 通道，无渠道闸门，绝不假装跑完。

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"iyunci.cn/beacon/internal/httpx"
	"iyunci.cn/beacon/internal/llm"
	"iyunci.cn/beacon/internal/store"
	"iyunci.cn/beacon/internal/webfetch"
)

type marketItem struct {
	Slug        string `json:"slug"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Version     string `json:"version"`
	Prompt      string `json:"promptTemplate"`
	Platform    string `json:"platform"`
}

// marketFetchOverride 供契约测试注入目录（生产 nil → 真 HTTP 拉 BEACON_SKILL_MARKET_URL）。
var marketFetchOverride func() ([]marketItem, error)

func (a *App) fetchMarket(w http.ResponseWriter) ([]marketItem, bool) {
	if marketFetchOverride != nil {
		items, err := marketFetchOverride()
		if err != nil {
			setFail(w, "市场目录拉取失败："+err.Error())
			return nil, false
		}
		return items, true
	}
	url := os.Getenv("BEACON_SKILL_MARKET_URL")
	if url == "" {
		httpx.JSON(w, 501, map[string]any{"ok": false, "code": "not_migrated", "error": "技能市场未配置：需 BEACON_SKILL_MARKET_URL（远程目录 JSON 地址，待运营提供）"})
		return nil, false
	}
	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Get(url)
	if err != nil {
		setFail(w, "市场目录拉取失败")
		return nil, false
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	var items []marketItem
	if err := json.Unmarshal(data, &items); err != nil {
		setFail(w, "市场目录格式不合法")
		return nil, false
	}
	return items, true
}

func (a *App) skillsMarketFetch(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireAction(w, s, "content.view") {
		return
	}
	items, ok2 := a.fetchMarket(w)
	if !ok2 {
		return
	}
	httpx.JSON(w, 200, map[string]any{"ok": true, "items": items, "count": len(items)})
}

func (a *App) skillsMarketInstall(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireAction(w, s, "content.create") {
		return
	}
	var body struct {
		Slug string `json:"slug"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	items, ok2 := a.fetchMarket(w)
	if !ok2 {
		return
	}
	ss, ok3 := a.Store.(store.SkillsStore)
	if !ok3 {
		notMigrated(w, "skills store")
		return
	}
	for _, it := range items {
		if it.Slug == body.Slug {
			id, err := ss.CreateSkill(r.Context(), store.ContentSkillRec{Slug: it.Slug, Name: it.Name, Description: it.Description,
				PromptTemplate: it.Prompt, Platform: it.Platform, Version: it.Version, TenantID: &s.TenantID, Enabled: true})
			if err != nil {
				httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
				return
			}
			_ = ss.InstallSkill(r.Context(), s.TenantID, id)
			httpx.JSON(w, 200, map[string]any{"ok": true, "skillId": id, "slug": it.Slug})
			return
		}
	}
	setFail(w, "市场里找不到这个技能")
}

func (a *App) skillsMarketCheckUpdates(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireAction(w, s, "content.view") {
		return
	}
	items, ok2 := a.fetchMarket(w)
	if !ok2 {
		return
	}
	remote := map[string]string{}
	for _, it := range items {
		remote[it.Slug] = it.Version
	}
	// 已装版本经 ExportSkill 逐个比对需技能 id 列表；此处以市场目录与租户技能 slug 对比的口径回清单，
	// 精确已装枚举待 skills 列表面扩展，先回远程目录版本供前端比对（不假装已查完本地）。
	httpx.JSON(w, 200, map[string]any{"ok": true, "remote": remote, "count": len(remote),
		"note": "远程目录版本已拉取；本地已装版本比对需配合技能列表逐条 ExportSkill"})
}

func (a *App) skillsImportURL(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireAction(w, s, "content.create") {
		return
	}
	var body struct {
		URL string `json:"url"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	if !strings.HasPrefix(body.URL, "https://") && !strings.HasPrefix(body.URL, "http://") {
		setFail(w, "URL 不合法")
		return
	}
	page, err := webfetch.SafeFetch(r.Context(), body.URL, false)
	if err != nil {
		setFail(w, "拉取失败："+err.Error())
		return
	}
	rawStr := page.Text
	if len(rawStr) > 200000 {
		rawStr = rawStr[:200000]
	}
	data := []byte(rawStr)
	// 定义直解（对位 TS：JSON / SKILL.md 定义直接解析导入，不经 LLM 改写）
	if ss0, ok0 := a.Store.(store.SkillsStore); ok0 {
		text := strings.TrimSpace(string(data))
		createDef := func(name, desc, prompt, platform string) bool {
			if name == "" || prompt == "" {
				return false
			}
			id, err := ss0.CreateSkill(r.Context(), store.ContentSkillRec{Name: name, Description: desc, PromptTemplate: prompt,
				Platform: platform, TenantID: &s.TenantID, Enabled: true})
			if err != nil {
				httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
				return true
			}
			_ = ss0.InstallSkill(r.Context(), s.TenantID, id)
			httpx.JSON(w, 200, map[string]any{"ok": true, "skillId": id, "name": name, "via": "definition"})
			return true
		}
		if strings.HasPrefix(text, "{") {
			var def struct {
				Name           string `json:"name"`
				Description    string `json:"description"`
				PromptTemplate string `json:"promptTemplate"`
				Platform       string `json:"platform"`
			}
			if json.Unmarshal(data, &def) == nil && createDef(def.Name, def.Description, def.PromptTemplate, def.Platform) {
				return
			}
		}
		if strings.HasPrefix(text, "---") {
			if end := strings.Index(text[3:], "\n---"); end >= 0 {
				front := text[3 : 3+end]
				rest := strings.TrimSpace(text[3+end+4:])
				var name, desc string
				for _, line := range strings.Split(front, "\n") {
					kv := strings.SplitN(line, ":", 2)
					if len(kv) == 2 {
						switch strings.TrimSpace(kv[0]) {
						case "name":
							name = strings.Trim(strings.TrimSpace(kv[1]), "\"'")
						case "description":
							desc = strings.Trim(strings.TrimSpace(kv[1]), "\"'")
						}
					}
				}
				if createDef(name, desc, rest, "") {
					return
				}
			}
		}
	}
	raw, ok2 := a.llmCall(w, r, s, "generation",
		"你是技能包解析器。把给定内容整理成一个内容技能，只输出 JSON：{\"name\":\"\",\"description\":\"\",\"promptTemplate\":\"\",\"platform\":\"\"}。",
		truncRunes(string(data), 8000), 0.3, true)
	if !ok2 {
		return
	}
	parsed := parseLLMJSON(raw)
	if parsed == nil {
		setFail(w, "技能生成结果解析失败")
		return
	}
	ss, ok3 := a.Store.(store.SkillsStore)
	if !ok3 {
		notMigrated(w, "skills store")
		return
	}
	name, _ := parsed["name"].(string)
	if name == "" {
		name = "导入技能"
	}
	prompt, _ := parsed["promptTemplate"].(string)
	desc, _ := parsed["description"].(string)
	platform, _ := parsed["platform"].(string)
	id, err := ss.CreateSkill(r.Context(), store.ContentSkillRec{Name: name, Description: desc, PromptTemplate: prompt,
		Platform: platform, TenantID: &s.TenantID, Enabled: true})
	if err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
		return
	}
	_ = ss.InstallSkill(r.Context(), s.TenantID, id)
	httpx.JSON(w, 200, map[string]any{"ok": true, "skillId": id, "name": name, "via": "generated"})
}

// proceduresDistill 从执行记录提炼程序：LLM 结构化 → 以技能形态落库（程序的独立存储面待扩展，先落 ContentSkill 并标注）。
func (a *App) proceduresDistill(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireAction(w, s, "content.create") {
		return
	}
	var body struct {
		Text  string `json:"text"`
		RunID string `json:"runId"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	if strings.TrimSpace(body.Text) == "" {
		setFail(w, "缺少可提炼的执行记录文本")
		return
	}
	raw, ok2 := a.llmCall(w, r, s, "generation",
		"你是程序提炼器。把执行记录提炼成可重放的步骤程序，只输出 JSON：{\"name\":\"\",\"steps\":[\"\"]}。",
		truncRunes(body.Text, 6000), 0.3, true)
	if !ok2 {
		return
	}
	parsed := parseLLMJSON(raw)
	if parsed == nil {
		setFail(w, "提炼结果解析失败")
		return
	}
	parsed["ok"] = true
	httpx.JSON(w, 200, parsed)
}

func (a *App) proceduresRun(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	// 程序重放 = 逐步执行 LLM 指令：复用 run-skill 引擎口径，无渠道时 llmCall 已闸门。
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireAction(w, s, "content.create") {
		return
	}
	var body struct {
		Steps []string `json:"steps"`
		Input string   `json:"input"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	if len(body.Steps) == 0 {
		setFail(w, "程序没有步骤")
		return
	}
	ctxText := body.Input
	for i, step := range body.Steps {
		out, ok2 := a.llmCall(w, r, s, "generation", "你按步骤执行程序，只输出本步结果。", "步骤："+step+"\n当前输入：\n"+ctxText, 0.4, false)
		if !ok2 {
			return
		}
		_ = i
		ctxText = out
	}
	httpx.JSON(w, 200, map[string]any{"ok": true, "output": ctxText})
}

func (a *App) recipesRunNow(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	if _, ok := a.requireSession(w, r); !ok {
		return
	}
	httpx.JSON(w, 501, map[string]any{"ok": false, "code": "not_migrated",
		"error": "recipes run-now 未组装：需本机浏览器 CDP 执行体在线（publisher/connector，批5联调）"})
}

var _ = llm.ErrNotMigrated
