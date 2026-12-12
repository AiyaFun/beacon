package api

import (
	"net/http"

	"iyunci.cn/beacon/internal/httpx"
	"iyunci.cn/beacon/internal/store"
)

// ── onboarding 页读面：初始值（人设卡+账号 handle）+预设赛道+平台清单，逐字段对 TS page ──

var onboardingNiches = []string{"职场成长", "家常菜", "母婴育儿", "健身减脂", "个人理财", "数码测评", "英语学习", "旅行攻略"}

var onboardingPlatforms = []map[string]string{
	{"id": "douyin", "name": "抖音"}, {"id": "xiaohongshu", "name": "小红书"},
	{"id": "wechat", "name": "微信公众号"}, {"id": "bilibili", "name": "B站"},
	{"id": "shipinhao", "name": "视频号"}, {"id": "x", "name": "X"},
	{"id": "youtube", "name": "YouTube"}, {"id": "tiktok", "name": "TikTok"},
	{"id": "weibo", "name": "微博"}, {"id": "kuaishou", "name": "快手"},
}

func (a *App) onboardingOverview(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	rawCard := "{}"
	handle := ""
	if ps, yes := a.Store.(store.PersonaReadStore); yes && s.AccountID != "" {
		rawCard, _, _ = ps.AccountPersonaRaw(r.Context(), s.AccountID)
		handle, _ = ps.AccountHandle(r.Context(), s.AccountID)
	}
	pd := parsePersonaCard(rawCard)
	httpx.JSON(w, 200, map[string]any{"ok": true, "demo": s.TenantID == "demo-tenant-fixed-0001",
		"initial":      map[string]any{"niche": pd.Niche, "platforms": pd.Platforms, "identity": pd.Identity, "handle": handle},
		"presetNiches": onboardingNiches, "platforms": onboardingPlatforms,
		"defaultPlatforms": []string{"xiaohongshu", "douyin"}, "maxPlatforms": 5,
		"nicheRule": "赛道 2–20 字",
		"steps": []map[string]string{
			{"n": "1", "t": "你是谁", "d": "赛道 + 主战平台（1–5）+ 一句话身份"},
			{"n": "2", "t": "同行", "d": "订阅同行、找回面感；链接解析定平台"},
			{"n": "3", "t": "开跑", "d": "八个来源逐个点亮 + 当场出第一份推荐"},
		},
		"migratedNote": "主页采集派发已接（/api/app/onboarding/collect-self，执行器闸+防双跑，轮17 A5）",
		"unmigrated":   []string{"当场推荐不在向导直触发真实采集（走 worker 既有流水线批次）", "保存时预装技能/智能体副作用未迁", "演示租户禁跑向导（要往自己工作区写）"}})
}

// builtinSkillI18N 内置技能名/描述 EN：逐条搬自 TS lib/skills/i18n.ts BUILTIN_SKILL_I18N（轮26，仅 6 个 slug 有 EN，
// 其余技能与租户自建技能 TS 同样回中文原文——getSkillDisplayName/Desc 的回退口径，不硬造）。
var builtinSkillI18N = map[string][2]string{
	"wechat-format":     {"WeChat Formatter", "Format copy directly for WeChat editor: intro + subheaders, key takeaway cards, quotes, and clean lists."},
	"xiaohongshu-card":  {"RED Card Formatter", "Transform copy into RED posts: catchy hook, emoji formatting, interactive ending question, topic tags, and 3 title candidates."},
	"douyin-spoken":     {"Douyin Spoken Script", "Convert draft into a 60s spoken script: first 3s hook, one sentence per line, [pause]/[emphasis] markers for easy teleprompting."},
	"shipinhao-script":  {"Channels Video Script", "Format draft into video script: opening hook, two-line visual/narration storyboard, section durations, and conversion call-to-action."},
	"zhihu-format":      {"Zhihu Long-form Formatter", "Format into Zhihu analytical articles: upfront conclusion, hierarchical headers, bold key phrases, evidence quotes, and summary."},
	"cover-multi-ratio": {"AI Multi-Ratio Cover", "One-click cover generation in Studio: automatic aspect ratio per platform (RED 3:4, Douyin 9:16, WeChat 2.35:1), prominent typography."},
}

// ── skills 页读面：对位 listSkillsForTenant + 做法/配方/自写工具 ──

func (a *App) skillsOverview(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	ss, yes := a.Store.(store.SkillsPageStore)
	if !yes {
		notMigrated(w, "skills page store")
		return
	}
	ctx := r.Context()
	skills, err := ss.SkillsAll(ctx, s.TenantID)
	if err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "技能清单读取失败"})
		return
	}
	procs, _ := ss.ProceduresFull(ctx, s.WorkspaceID)
	recipes, _ := ss.RecipesFull(ctx, s.WorkspaceID)
	tools, _ := ss.AiToolsFull(ctx, s.WorkspaceID)
	installed, custom := 0, 0
	skillRows := []map[string]any{}
	for _, sk := range skills {
		if sk.Installed {
			installed++
		}
		if !sk.IsBuiltin {
			custom++
		}
		row := map[string]any{"id": sk.ID, "slug": sk.Slug, "name": sk.Name, "description": sk.Description, "emoji": sk.Emoji, "platform": sk.Platform, "category": sk.Category, "outputKind": sk.OutputKind, "isBuiltin": sk.IsBuiltin, "installed": sk.Installed, "enabled": sk.Enabled}
		if tr, ok := builtinSkillI18N[sk.Slug]; ok {
			row["nameEn"] = tr[0]
			row["descriptionEn"] = tr[1]
			if resolveLang(r) == "en" {
				row["name"] = tr[0]
				row["description"] = tr[1]
			}
		}
		skillRows = append(skillRows, row)
	}
	procRows := []map[string]any{}
	for _, pf := range procs {
		steps := pf.Steps
		if steps == nil {
			steps = []map[string]string{}
		}
		procRows = append(procRows, map[string]any{"id": pf.ID, "name": pf.Name, "description": pf.Description, "usedCount": pf.UsedCount, "steps": steps})
	}
	recipeRows := []map[string]any{}
	for _, rf := range recipes {
		m := map[string]any{"id": rf.ID, "name": rf.Name, "origin": rf.Origin, "status": rf.Status, "version": rf.Version, "failCount": rf.FailCount, "fields": rf.Fields, "total": rf.Total, "last": nil}
		if rf.LastAt != nil {
			m["last"] = map[string]any{"at": rf.LastAt, "got": rf.LastGot, "want": rf.LastWant, "rowCount": rf.LastRowCount, "pairs": rf.LastPairs}
		}
		recipeRows = append(recipeRows, m)
	}
	toolRows := []map[string]any{}
	for _, t := range tools {
		uses := t.Uses
		if uses == nil {
			uses = []string{}
		}
		toolRows = append(toolRows, map[string]any{"id": t.ID, "name": t.Name, "label": t.Label, "description": t.Description, "uses": uses, "code": t.Code, "status": t.Status, "write": t.Write, "costly": t.Costly, "contract": t.Contract, "usedCount": t.UsedCount, "lastError": t.LastError, "createdAt": t.CreatedAt})
	}
	httpx.JSON(w, 200, map[string]any{"ok": true, "skills": skillRows,
		"stats":      map[string]any{"total": len(skills), "installed": installed, "custom": custom, "builtin": len(skills) - custom},
		"procedures": procRows, "recipes": recipeRows, "aiTools": toolRows,
		"canManage":  canRole(s.Role, "content.create"),
		"edition":    map[string]any{"aiAuthoredTools": a.editionCan("aiAuthoredTools"), "localBrowser": a.editionCan("localBrowser")},
		"unmigrated": []string{"技能执行走既有 Go 口径（studio run-skill 白名单/沙箱闸已在，本样板不新增执行通道）", "技能市场（线上目录为空则不展示）", "view=abilities 能力注册表全表", "采集配方跑一次/自写工具执行（需沙箱与人工确认，未迁）"}})
}
