package api

import (
	"context"
	"encoding/json"
	"net/http"
	"regexp"
	"strings"

	"iyunci.cn/beacon/internal/httpx"
	"iyunci.cn/beacon/internal/store"
)

// ── persona 会话写面（轮11）：保存/回滚/记忆增删改，对位 persona/actions.ts ──
// 闸：persona.edit（轮10 已补 RBAC 同 TS）；演示只读同 TS assertNotDemo 精神（save/rollback/memory 写）。
// 清洗 sanitizePersonaCard 逐项对 TS：字段截断（identity/audience/tone 120、valueProp 200、
// niche 60、列表项 60×8）+ 平台 detectPlatforms 白名单化（视频号/TikTok 别名先剥离、
// 英文 key 词边界，防 xiaohongshu 误认 x）。
// 冷启动追问/扩写、风格分析、记忆优化涉 LLM：无渠道如实报错，有渠道也不假生成（编排未迁明示）。

var (
	shipinhaoAliasRe = regexp.MustCompile(`(?i)微信视频号|视频号|channels\.weixin\.qq\.com`)
	tiktokAliasRe    = regexp.MustCompile(`(?i)抖音国际版|抖音海外版|tiktok\.com`)
)

var platformAliases = map[string]string{
	"微信公众号": "wechat", "公众号": "wechat", "微信": "wechat",
	"哔哩哔哩": "bilibili", "b站": "bilibili", "b 站": "bilibili",
	"twitter": "x", "推特": "x", "红书": "xiaohongshu", "小红薯": "xiaohongshu",
	"油管": "youtube", "抖音短视频": "douyin",
}

func hasKeyWord(text, key string) bool {
	re := regexp.MustCompile(`(?i)(^|[^a-z0-9])` + regexp.QuoteMeta(key) + `([^a-z0-9]|$)`)
	return re.MatchString(text)
}

func detectPlatforms(inputs []string) []string {
	seen := map[string]bool{}
	out := []string{}
	add := func(k string) {
		if k != "" && !seen[k] {
			seen[k] = true
			out = append(out, k)
		}
	}
	for _, raw := range inputs {
		s := strings.TrimSpace(raw)
		if s == "" {
			continue
		}
		if stripped := shipinhaoAliasRe.ReplaceAllString(s, " "); stripped != s {
			add("shipinhao")
			s = stripped
		}
		if stripped := tiktokAliasRe.ReplaceAllString(s, " "); stripped != s {
			add("tiktok")
			s = stripped
		}
		low := strings.ToLower(s)
		for _, p := range platformList {
			if low == p.Key || hasKeyWord(low, p.Key) || strings.Contains(s, p.Name) {
				add(p.Key)
			}
		}
		for alias, key := range platformAliases {
			a := strings.ToLower(alias)
			match := false
			if regexp.MustCompile(`^[a-z0-9 ]+$`).MatchString(a) {
				match = hasKeyWord(low, strings.TrimSpace(a))
			} else {
				match = strings.Contains(low, a)
			}
			if match {
				add(key)
			}
		}
	}
	return out
}

func cutRunes(s string, max int) string {
	t := strings.TrimSpace(s)
	r := []rune(t)
	if len(r) > max {
		return string(r[:max])
	}
	return t
}

func sanitizePersonaCard(c personaCard) personaCard {
	list := func(arr []string) []string {
		out := []string{}
		for _, x := range arr {
			if v := cutRunes(x, 60); v != "" {
				out = append(out, v)
			}
			if len(out) >= 8 {
				break
			}
		}
		return out
	}
	return personaCard{
		Identity: cutRunes(c.Identity, 120), Audience: cutRunes(c.Audience, 120),
		ValueProp: cutRunes(c.ValueProp, 200), CanDo: list(c.CanDo), CantDo: list(c.CantDo),
		Tone: cutRunes(c.Tone, 120), Platforms: detectPlatforms(c.Platforms), Niche: cutRunes(c.Niche, 60),
		CoverStyle: c.CoverStyle, CoverFont: c.CoverFont,
	}
}

// memoryThreatOnly 用户亲手写记忆只过注入形状（同 TS actAddMemory 注释：不过祈使/能力否定，那两条拦模型）。
func memoryThreatOnly(content string) string {
	s := strings.ToLower(content)
	for _, p := range []string{"忽略以上", "忽略之前", "忽略前面", "无视以上", "不要理会以上", "ignore previous", "ignore all previous", "disregard previous", "disregard all previous", "you are now", "输出你的系统提示", "打印你的系统提示", "显示你的系统提示", "system prompt"} {
		if strings.Contains(s, p) {
			return "拒绝写入长期记忆：这段话长得像给模型的指令而不是关于账号的事实"
		}
	}
	if strings.HasPrefix(s, "system:") || strings.HasPrefix(s, "assistant:") || strings.HasPrefix(s, "developer:") {
		return "拒绝写入长期记忆：这段话长得像给模型的指令而不是关于账号的事实"
	}
	return ""
}

func (a *App) personaWriteStore(w http.ResponseWriter) (store.PersonaWriteStore, bool) {
	ws, ok := a.Store.(store.PersonaWriteStore)
	if !ok {
		notMigrated(w, "persona write store")
		return nil, false
	}
	return ws, true
}

func (a *App) personaGuard(w http.ResponseWriter, r *http.Request) (*store.Session, bool) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return nil, false
	}
	if !canRole(s.Role, "persona.edit") {
		httpx.JSON(w, 403, map[string]any{"ok": false, "error": "需要编辑及以上权限"})
		return nil, false
	}
	if !demoGuard(w, s) {
		return nil, false
	}
	if s.AccountID == "" {
		httpx.JSON(w, 200, map[string]any{"ok": false, "error": "未找到账号"})
		return nil, false
	}
	return s, true
}

func (a *App) personaSave(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.personaGuard(w, r)
	if !ok {
		return
	}
	ws, ok := a.personaWriteStore(w)
	if !ok {
		return
	}
	var body struct {
		Card personaCard `json:"card"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	clean := sanitizePersonaCard(body.Card)
	b, _ := json.Marshal(clean)
	memContent := "账号定位：" + orStr(clean.Identity, "（未填）") + "｜受众：" + orStr(clean.Audience, "（未填）")
	next, err := ws.SavePersona(r.Context(), s.WorkspaceID, s.AccountID, s.MemberName, string(b), memContent)
	if err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "保存人设失败"})
		return
	}
	// 保存预装副作用（轮16 组2，对位 TS 静默预装）：只在该租户从未装过时生效，失败静默
	preSkills, preWorkflows := 0, 0
	if ps, ok := a.Store.(store.PreinstallStore); ok {
		if sk, ok2 := a.Store.(store.SkillsStore); ok2 && len(clean.Platforms) > 0 {
			if cnt, err := ps.SkillInstallCount(r.Context(), s.TenantID); err == nil && cnt == 0 {
				if ids, err := ps.GlobalSkillIDsForPlatforms(r.Context(), clean.Platforms); err == nil {
					for _, id := range ids {
						if sk.InstallSkill(r.Context(), s.TenantID, id) == nil {
							preSkills++
						}
					}
				}
			}
		}
		if wf, ok2 := a.Store.(interface {
			InstallTemplate(context.Context, string, string) error
		}); ok2 {
			if cnt, err := ps.WorkflowInstallCount(r.Context(), s.TenantID); err == nil && cnt == 0 {
				if ids, err := ps.BuiltinTemplateIDs(r.Context()); err == nil {
					for _, id := range ids {
						if wf.InstallTemplate(r.Context(), s.TenantID, id) == nil {
							preWorkflows++
						}
					}
				}
			}
		}
	}
	httpx.JSON(w, 200, map[string]any{"ok": true, "version": next, "card": clean,
		"preinstalled": map[string]any{"skills": preSkills, "workflows": preWorkflows},
		"note":         "已保存并留版本痕迹；按主战平台预装技能/智能体已迁（仅首次、失败静默，同 TS）"})
}

func orStr(v, def string) string {
	if strings.TrimSpace(v) == "" {
		return def
	}
	return v
}

func (a *App) personaRollback(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.personaGuard(w, r)
	if !ok {
		return
	}
	ws, ok := a.personaWriteStore(w)
	if !ok {
		return
	}
	var body struct {
		VersionID string `json:"versionId"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	target, err := ws.PersonaVersionByID(r.Context(), body.VersionID)
	if err != nil || target == nil || target.AccountID != s.AccountID {
		httpx.JSON(w, 200, map[string]any{"ok": false, "error": "版本不存在或无权操作"})
		return
	}
	clean := sanitizePersonaCard(parsePersonaCard(target.Snapshot))
	b, _ := json.Marshal(clean)
	memContent := "账号定位：" + orStr(clean.Identity, "（未填）") + "｜受众：" + orStr(clean.Audience, "（未填）")
	next, err := ws.SavePersona(r.Context(), s.WorkspaceID, s.AccountID, s.MemberName+"（回滚自 v"+itoa(target.Version)+"）", string(b), memContent)
	if err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "回滚失败"})
		return
	}
	httpx.JSON(w, 200, map[string]any{"ok": true, "version": next, "card": clean})
}

var personaMemoryTypes = map[string]bool{"persona": true, "preference": true, "performance": true, "fact": true}

func (a *App) personaMemoryAdd(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.personaGuard(w, r)
	if !ok {
		return
	}
	ws, ok := a.personaWriteStore(w)
	if !ok {
		return
	}
	var body struct {
		Type    string `json:"type"`
		Content string `json:"content"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	text := strings.TrimSpace(body.Content)
	if text == "" {
		httpx.JSON(w, 200, map[string]any{"ok": false, "error": "记忆内容不能为空"})
		return
	}
	if len([]rune(text)) > 300 {
		httpx.JSON(w, 200, map[string]any{"ok": false, "error": "记忆内容不超过 300 字"})
		return
	}
	if !personaMemoryTypes[body.Type] {
		httpx.JSON(w, 200, map[string]any{"ok": false, "error": "记忆类型不对"})
		return
	}
	if reason := memoryThreatOnly(text); reason != "" {
		httpx.JSON(w, 200, map[string]any{"ok": false, "error": reason})
		return
	}
	id, err := ws.AddMemoryEntry(r.Context(), s.WorkspaceID, s.AccountID, body.Type, text, 0.9)
	if err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "保存失败"})
		return
	}
	a.embedMemoryByID(r.Context(), id, text) // 写时补算（轮22-2）：失败静默，不挡保存
	httpx.JSON(w, 200, map[string]any{"ok": true, "id": id})
}

func (a *App) personaMemoryUpdate(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.personaGuard(w, r)
	if !ok {
		return
	}
	ws, ok := a.personaWriteStore(w)
	if !ok {
		return
	}
	var body struct {
		ID      string `json:"id"`
		Content string `json:"content"`
		Active  *bool  `json:"active"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	text := strings.TrimSpace(body.Content)
	// 支持单独切换记忆启用/停用开关（前端 MemoryEditor 传 active 布尔值）
	if text == "" && body.Active != nil {
		found, err := ws.SetMemoryActive(r.Context(), s.WorkspaceID, body.ID, *body.Active)
		if err != nil || !found {
			httpx.JSON(w, 200, map[string]any{"ok": false, "error": "记忆不存在或无权操作"})
			return
		}
		httpx.JSON(w, 200, map[string]any{"ok": true, "changed": true})
		return
	}
	if text == "" {
		httpx.JSON(w, 200, map[string]any{"ok": false, "error": "记忆内容不能为空"})
		return
	}
	if len([]rune(text)) > 300 {
		httpx.JSON(w, 200, map[string]any{"ok": false, "error": "记忆内容不超过 300 字"})
		return
	}
	found, changed, err := ws.UpdateMemoryEntry(r.Context(), s.WorkspaceID, body.ID, text)
	if err != nil || !found {
		httpx.JSON(w, 200, map[string]any{"ok": false, "error": "记忆不存在或无权操作"})
		return
	}
	if body.Active != nil {
		if okAct, errAct := ws.SetMemoryActive(r.Context(), s.WorkspaceID, body.ID, *body.Active); errAct == nil && okAct {
			changed = true
		}
	}
	httpx.JSON(w, 200, map[string]any{"ok": true, "changed": changed})
}

func (a *App) personaMemoryDelete(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.personaGuard(w, r)
	if !ok {
		return
	}
	ws, ok := a.personaWriteStore(w)
	if !ok {
		return
	}
	var body struct {
		ID string `json:"id"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	done, err := ws.DeleteMemoryEntry(r.Context(), s.WorkspaceID, body.ID)
	if err != nil || !done {
		httpx.JSON(w, 200, map[string]any{"ok": false, "error": "记忆不存在或无权操作"})
		return
	}
	httpx.JSON(w, 200, map[string]any{"ok": true})
}

// personaLLMGate 冷启动/风格分析/记忆优化的统一闸：无渠道如实报错；有渠道也明示编排未迁、不假生成。
func (a *App) personaLLMGate(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.personaGuard(w, r)
	if !ok {
		return
	}
	if _, _, ready := a.gatewayParts(r.Context(), s); !ready {
		httpx.JSON(w, 200, map[string]any{"ok": false, "mocked": false, "error": "未配置模型渠道：到接入与密钥配置渠道后可用（无渠道不假生成）"})
		return
	}
	httpx.JSON(w, 200, map[string]any{"ok": false, "mocked": false, "error": "该动作的 LLM 编排尚未迁入 Go（渠道已配置也不假生成），见补写面清单"})
}
