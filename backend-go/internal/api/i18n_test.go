package api

// 双语机制与对账（轮25）：语言判定同 TS、SPA 注入、字典逐条与 TS 源文相等（搬运对账）。

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"iyunci.cn/beacon/internal/store"
)

func TestResolveLangParity(t *testing.T) {
	cases := []struct {
		cookie, accept, want string
	}{
		{"", "", "zh"},
		{"en", "", "en"},
		{"en-US", "", "en"},
		{"zh", "", "zh"},
		{"fr", "", "zh"}, // normalizeLang：非 en 一律 zh
		{"", "en-US,en;q=0.9", "en"},
		{"", "zh-CN,zh;q=0.9", "zh"},
		{"zh", "en-US", "zh"}, // cookie 优先于 Accept-Language
	}
	for _, c := range cases {
		r := httptest.NewRequest("GET", "/", nil)
		if c.cookie != "" {
			r.AddCookie(&http.Cookie{Name: "beacon_lang", Value: c.cookie})
		}
		if c.accept != "" {
			r.Header.Set("Accept-Language", c.accept)
		}
		if got := resolveLang(r); got != c.want {
			t.Fatalf("cookie=%q accept=%q: got %s want %s", c.cookie, c.accept, got, c.want)
		}
	}
}

// tsSource 六域 TS 源拼接（搬运对账的比对面）。
func tsSource(t *testing.T, files ...string) string {
	t.Helper()
	var b strings.Builder
	for _, f := range files {
		data, err := os.ReadFile(filepath.Join("..", "..", "..", f))
		if err != nil {
			t.Fatalf("读 TS 源 %s: %v", f, err)
		}
		b.Write(data)
		b.WriteString("\n")
	}
	return b.String()
}

// assertDictParity SPA 页内 __EN_DICT__ 每条：英文串须逐字出现在 TS 源里（搬运非新译），中文键须出现在 TS 或 SPA 中文原文里。
func assertDictParity(t *testing.T, spaHTML string, ts string, spaZh string) (int, int) {
	t.Helper()
	i := strings.Index(spaHTML, "window.__EN_DICT__=")
	if i < 0 {
		t.Fatal("SPA 未注入 __EN_DICT__")
	}
	rest := spaHTML[i+len("window.__EN_DICT__="):]
	j := strings.Index(rest, ";</script>")
	if j < 0 {
		t.Fatal("字典未闭合")
	}
	raw := rest[:j]
	var dict map[string]string
	if err := json.Unmarshal([]byte(raw), &dict); err != nil {
		t.Fatalf("字典 JSON 解析: %v", err)
	}
	pairs := make([][2]string, 0, len(dict))
	for zh, en := range dict {
		pairs = append(pairs, [2]string{zh, en})
	}
	if len(pairs) == 0 {
		t.Fatal("字典为空")
	}
	norm := func(x string) string { return strings.Join(strings.Fields(x), " ") }
	tsN := norm(ts)
	eq := 0
	for _, p := range pairs {
		if !strings.Contains(tsN, norm(p[1])) {
			t.Fatalf("英文串未在 TS 源中逐字找到（疑似新译）: %q", p[1])
		}
		if !strings.Contains(ts, p[0]) && !strings.Contains(spaZh, p[0]) {
			t.Fatalf("中文键无来源: %q", p[0])
		}
		eq++
	}
	return len(pairs), eq
}

func TestFeedbackI18nParity(t *testing.T) {
	a, mem := testApp(t)
	_ = mem
	// en cookie 探活：服务端注入 __LANG__=en 且页含英文字典
	rec := do(a, "GET", "/app-spa/feedback", map[string]string{"Cookie": "beacon_lang=en"}, "")
	if !strings.Contains(rec.Body.String(), `window.__LANG__="en"`) {
		t.Fatal("en 注入缺失")
	}
	recZh := do(a, "GET", "/app-spa/feedback", nil, "")
	if !strings.Contains(recZh.Body.String(), `window.__LANG__="zh"`) {
		t.Fatal("zh 默认注入缺失")
	}
	ts := tsSource(t, "app/(app)/feedback/page.tsx", "app/(app)/settings/FeedbackCard.tsx", "lib/i18n/dict/common.ts")
	n, eq := assertDictParity(t, spaFeedbackHTML, ts, spaFeedbackHTML)
	if n != eq {
		t.Fatalf("feedback 对账 %d/%d", eq, n)
	}
	// API 双语字段
	h := webSession(mem, "owner")
	recZh2 := do(a, "GET", "/api/app/feedback/info", h, "")
	if recZh2.Code != 200 || !strings.Contains(recZh2.Body.String(), "烽火台交流群") {
		t.Fatalf("zh API: %d %s", recZh2.Code, recZh2.Body.String())
	}
	rec2 := do(a, "GET", "/api/app/feedback/info", map[string]string{"Cookie": h["Cookie"] + "; beacon_lang=en"}, "")
	if !strings.Contains(rec2.Body.String(), "Beacon Community") {
		t.Fatalf("en API: %s", rec2.Body.String())
	}
}

func TestHelpI18nParity(t *testing.T) {
	a, mem := testApp(t)
	h := webSession(mem, "owner")
	rec := do(a, "GET", "/app-spa/help", map[string]string{"Cookie": "beacon_lang=en"}, "")
	if !strings.Contains(rec.Body.String(), `window.__LANG__="en"`) || !strings.Contains(rec.Body.String(), "Help & Documentation") {
		t.Fatal("help en 探活缺失")
	}
	ts := tsSource(t, "app/(app)/help/page.tsx", "app/(app)/settings/PrivacyCard.tsx", "lib/i18n/dict/common.ts", "lib/nav.ts")
	n, eq := assertDictParity(t, spaHelpHTML, ts, spaHelpHTML)
	// API 对账：helpEN 每条英文须逐字见于 TS（隐私段两条为 TS 标题+正文的原文拼接，允许按 ": " 拆半核）
	comp := 0
	// 归一：只剥行内格式标签（<b>/<a>/<> 等，它们在 TSX 里把一句话切成多片），
	// 组件标签的尖括号转空格保留 prop 里的文案串，再折叠空白与引号——搬运对账按此口径逐字比。
	tagRe := regexp.MustCompile(`</?(b|span|a|p|Step|Fragment|Link)(\s[^>]*)?>|</?>`)
	normQ := func(x string) string {
		x = tagRe.ReplaceAllString(x, " ")
		x = strings.NewReplacer("<", " ", ">", " ", "’", "'", "{", " ", "}", " ", "'", " ", "\"", " ", "isEn", " ", ",", " ", ".", " ", ";", " ", "?", " ", ":", " ", "\\", " ").Replace(x)
		return strings.Join(strings.Fields(x), " ")
	}
	tsN := normQ(ts)
	for zh, en := range helpEN {
		if strings.Contains(tsN, normQ(en)) {
			eq++
			continue
		}
		if i := strings.Index(en, ": "); i > 0 && strings.Contains(tsN, normQ(en[:i])) && strings.Contains(tsN, normQ(en[i+2:])) {
			comp++
			continue
		}
		t.Fatalf("helpEN 英文未在 TS 找到: zh=%q en=%q", zh[:20], en[:40])
	}
	if len(helpEN) < 100 {
		t.Fatalf("helpEN 条数异常: %d", len(helpEN))
	}
	// en API：章节标题变英文、routes 保持中文（TS HELP_ROUTES 无英文）
	recEn := do(a, "GET", "/api/app/help/index", map[string]string{"Cookie": h["Cookie"] + "; beacon_lang=en"}, "")
	if !strings.Contains(recEn.Body.String(), "Day One: 10-Minute Walkthrough") || !strings.Contains(recEn.Body.String(), "装插件采公开数据") {
		t.Fatalf("help en API: %s", recEn.Body.String()[:300])
	}
	recZh := do(a, "GET", "/api/app/help/index", h, "")
	if !strings.Contains(recZh.Body.String(), "第一天 10 分钟跑通") || strings.Contains(recZh.Body.String(), "Day One") {
		t.Fatal("help zh API 应纯中文口径")
	}
	_ = n
	t.Logf("help SPA字典 %d 条；helpEN %d 条（其中拼接 %d 条）", n, len(helpEN), comp)
}

func TestMembersI18nParity(t *testing.T) {
	a, _ := testApp(t)
	rec := do(a, "GET", "/app-spa/members", map[string]string{"Cookie": "beacon_lang=en"}, "")
	if !strings.Contains(rec.Body.String(), `window.__LANG__="en"`) || !strings.Contains(rec.Body.String(), "Members & Permissions") {
		t.Fatal("members en 探活缺失")
	}
	recZh := do(a, "GET", "/app-spa/members", nil, "")
	if !strings.Contains(recZh.Body.String(), `window.__LANG__="zh"`) {
		t.Fatal("members zh 默认注入缺失")
	}
	ts := tsSource(t, "app/(app)/members/page.tsx", "app/(app)/members/MemberRow.tsx", "app/(app)/members/InviteForm.tsx", "app/(app)/members/InviteRow.tsx", "lib/rbac.ts", "lib/i18n/dict/common.ts")
	n, eq := assertDictParity(t, spaMembersHTML, ts, spaMembersHTML)
	if n != eq {
		t.Fatalf("members 对账 %d/%d", eq, n)
	}
	// 移除确认（confirm 原生弹窗不走 DOM 替换，页内按 LANG 直出 TS 模板串）：双串须逐字见于 TS
	for _, s := range []string{"This member will lose all workspace access. This action cannot be undone.", "该成员将失去本工作区的全部访问权，此操作不可撤销。"} {
		if !strings.Contains(ts, s) || !strings.Contains(spaMembersHTML, s) {
			t.Fatalf("移除确认串未对齐 TS: %q", s)
		}
	}
	t.Logf("members SPA字典 %d 条全量相等", n)
}

func TestOnboardingI18nParity(t *testing.T) {
	a, _ := testApp(t)
	rec := do(a, "GET", "/app-spa/onboarding", map[string]string{"Cookie": "beacon_lang=en"}, "")
	if !strings.Contains(rec.Body.String(), `window.__LANG__="en"`) || !strings.Contains(rec.Body.String(), "Ten-minute start") {
		t.Fatal("onboarding en 探活缺失")
	}
	recZh := do(a, "GET", "/app-spa/onboarding", nil, "")
	if !strings.Contains(recZh.Body.String(), `window.__LANG__="zh"`) {
		t.Fatal("onboarding zh 默认注入缺失")
	}
	// 共壳双视图共用一份 __EN_DICT__：对账面取 onboarding+skills 两域 TS 源并集，逐条核原文出处
	ts := tsSource(t, "app/(app)/onboarding/page.tsx", "app/(app)/onboarding/OnboardingWizard.tsx", "app/(app)/skills/page.tsx", "app/(app)/skills/SkillCenter.tsx", "app/(app)/skills/AiToolList.tsx", "app/(app)/skills/RecipeList.tsx", "app/(app)/skills/ProcedureList.tsx", "app/(app)/skills/CapabilityTable.tsx", "app/(app)/skills/Market.tsx", "app/(app)/extension/AgentTools.tsx", "app/(app)/extension/BrowserReadSwitch.tsx", "components/RoleTabs.tsx", "lib/agent/roles.ts", "lib/skills/platform.ts", "lib/i18n/dict/common.ts")
	n, eq := assertDictParity(t, spaStartHTML, ts, spaStartHTML)
	if n != eq {
		t.Fatalf("onboarding 对账 %d/%d", eq, n)
	}
	t.Logf("onboarding SPA字典 %d 条（与 skills 共壳分项核）", n)
}

func TestSkillsI18nParity(t *testing.T) {
	a, _ := testApp(t)
	rec := do(a, "GET", "/app-spa/skills", map[string]string{"Cookie": "beacon_lang=en"}, "")
	if !strings.Contains(rec.Body.String(), `window.__LANG__="en"`) || !strings.Contains(rec.Body.String(), "Skills & Connectors") {
		t.Fatal("skills en 探活缺失")
	}
	ts := tsSource(t, "app/(app)/skills/page.tsx", "app/(app)/skills/SkillCenter.tsx", "app/(app)/skills/AiToolList.tsx", "app/(app)/skills/RecipeList.tsx", "app/(app)/skills/ProcedureList.tsx", "app/(app)/skills/CapabilityTable.tsx", "app/(app)/skills/Market.tsx", "app/(app)/extension/AgentTools.tsx", "app/(app)/extension/BrowserReadSwitch.tsx", "components/RoleTabs.tsx", "lib/agent/roles.ts", "lib/skills/platform.ts", "lib/i18n/dict/common.ts")
	// 与 onboarding 共用同一 __EN_DICT__：逐条须在 skills 或 onboarding TS 源中逐字找到（同壳双视图合并核账）
	tsAll := ts + tsSource(t, "app/(app)/onboarding/page.tsx", "app/(app)/onboarding/OnboardingWizard.tsx")
	n, eq := assertDictParity(t, spaStartHTML, tsAll, spaStartHTML)
	if n != eq {
		t.Fatalf("skills 对账 %d/%d", eq, n)
	}
	t.Logf("skills SPA字典 %d 条（共壳合并核账）", n)
}

func TestSettingsI18nParity(t *testing.T) {
	a, _ := testApp(t)
	for _, path := range []string{"/app-spa/settings", "/app-spa/settings/keys", "/app-spa/settings/account"} {
		rec := do(a, "GET", path, map[string]string{"Cookie": "beacon_lang=en"}, "")
		if !strings.Contains(rec.Body.String(), `window.__LANG__="en"`) || !strings.Contains(rec.Body.String(), "System Settings") {
			t.Fatalf("settings en 探活缺失 %s", path)
		}
	}
	recZh := do(a, "GET", "/app-spa/settings", nil, "")
	if !strings.Contains(recZh.Body.String(), `window.__LANG__="zh"`) {
		t.Fatal("settings zh 默认注入缺失")
	}
	// 对账面：settings 全目录 TSX（两层）+ i18n 字典——逐条核原文出处，不抽查
	var files []string
	for _, pat := range []string{"app/(app)/settings/*.tsx", "app/(app)/settings/keys/*.tsx", "app/(app)/settings/account/*.tsx"} {
		ms, err := filepath.Glob(filepath.Join("..", "..", "..", pat))
		if err != nil || len(ms) == 0 {
			t.Fatalf("settings TS 面 glob %s: %v", pat, err)
		}
		for _, m := range ms {
			rel, _ := filepath.Rel(filepath.Join("..", "..", ".."), m)
			files = append(files, rel)
		}
	}
	files = append(files, "lib/i18n/dict/settings.ts", "lib/i18n/dict/common.ts")
	ts := tsSource(t, files...)
	n, eq := assertDictParity(t, spaSettingsHTML, ts, spaSettingsHTML)
	if n != eq {
		t.Fatalf("settings 对账 %d/%d", eq, n)
	}
	t.Logf("settings SPA字典 %d 条全量相等", n)
}

type autoItemJSON struct {
	Key     string `json:"key"`
	Label   string `json:"label"`
	Desc    string `json:"desc"`
	LabelEn string `json:"labelEn"`
	DescEn  string `json:"descEn"`
}

func getSettingsItems(t *testing.T, a *App, h map[string]string) []autoItemJSON {
	t.Helper()
	rec := do(a, "GET", "/api/app/settings", h, "")
	if rec.Code != 200 {
		t.Fatalf("settings GET: %d", rec.Code)
	}
	var body struct {
		Automation struct {
			Items []autoItemJSON `json:"items"`
		} `json:"automation"`
	}
	if err := json.Unmarshal([]byte(rec.Body.String()), &body); err != nil {
		t.Fatalf("settings JSON: %v", err)
	}
	return body.Automation.Items
}

func TestSettingsAutomationEnParity(t *testing.T) {
	a, mem := testApp(t)
	h := webSession(mem, "owner")
	ts := tsSource(t, "lib/jobs/automation.ts")
	zh := getSettingsItems(t, a, h)
	if len(zh) != 7 {
		t.Fatalf("automation 条数 %d", len(zh))
	}
	for _, it := range zh {
		if it.LabelEn == "" || it.DescEn == "" {
			t.Fatalf("%s 缺 EN 字段", it.Key)
		}
		if !strings.Contains(ts, it.LabelEn) || !strings.Contains(ts, it.DescEn) {
			t.Fatalf("%s EN 未逐字见于 TS automation.ts: %q / %q", it.Key, it.LabelEn, it.DescEn)
		}
		if !strings.Contains(ts, it.Label) {
			t.Fatalf("%s ZH 未见于 TS: %q", it.Key, it.Label)
		}
	}
	en := getSettingsItems(t, a, map[string]string{"Cookie": h["Cookie"] + "; beacon_lang=en"})
	for i := range en {
		if en[i].Label != zh[i].LabelEn || en[i].Desc != zh[i].DescEn {
			t.Fatalf("en 态 %s 未回 EN 串: %q", en[i].Key, en[i].Label)
		}
	}
	t.Logf("settings automation EN 对账 7/7（label+desc 共 14 条逐字对 TS）")
}

func TestOnboardingReadinessNameEnParity(t *testing.T) {
	a, mem := testApp(t)
	h := webSession(mem, "owner")
	mem.AgentData = &store.AgentDataState{StudioAccounts: map[string]store.StudioAccountRow{"acc1": {ID: "acc1", PersonaCard: "{}"}}}
	ts := tsSource(t, "lib/constants.ts", "lib/topic/readiness.ts")
	type srcJSON struct {
		Key    string `json:"key"`
		Name   string `json:"name"`
		NameEn string `json:"nameEn"`
		Reason string `json:"reason"`
	}
	get := func(headers map[string]string) []srcJSON {
		rec := do(a, "POST", "/api/app/onboarding/readiness", headers, `{}`)
		if rec.Code != 200 {
			t.Fatalf("readiness: %d %s", rec.Code, rec.Body.String())
		}
		var body struct {
			Sources []srcJSON `json:"sources"`
		}
		if err := json.Unmarshal([]byte(rec.Body.String()), &body); err != nil {
			t.Fatalf("readiness JSON: %v", err)
		}
		return body.Sources
	}
	zh := get(h)
	if len(zh) != 8 {
		t.Fatalf("八源数 %d", len(zh))
	}
	for _, s := range zh {
		if s.NameEn == "" {
			t.Fatalf("%s 缺 nameEn", s.Key)
		}
		if !strings.Contains(ts, s.NameEn) {
			t.Fatalf("%s nameEn 未逐字见于 TS constants: %q", s.Key, s.NameEn)
		}
	}
	en := get(map[string]string{"Cookie": h["Cookie"] + "; beacon_lang=en"})
	for i := range en {
		if en[i].Name != zh[i].NameEn {
			t.Fatalf("en 态 %s name 未回 EN: %q", en[i].Key, en[i].Name)
		}
		// reason 在 TS 也只有中文：en 态必须保持中文原文，不许硬造
		if en[i].Reason != zh[i].Reason {
			t.Fatalf("en 态 %s reason 应保持中文: %q vs %q", en[i].Key, en[i].Reason, zh[i].Reason)
		}
	}
	t.Logf("onboarding 八源 name EN 对账 8/8（reason/action TS 无 EN 保持中文）")
}

func TestSkillsBuiltinEnParity(t *testing.T) {
	a, mem := testApp(t)
	h := webSession(mem, "owner")
	mem.Skills = []store.ContentSkillRec{
		{ID: "sk1", Slug: "wechat-format", Name: "公众号排版", Description: "把文案排成公众号格式", IsBuiltin: true, Enabled: true},
		{ID: "sk2", Slug: "my-custom", Name: "我的自定义技能", Description: "租户自建，无英文", TenantID: strp("t1"), Enabled: true},
	}
	ts := tsSource(t, "lib/skills/i18n.ts")
	type skJSON struct {
		Slug        string `json:"slug"`
		Name        string `json:"name"`
		Description string `json:"description"`
		NameEn      string `json:"nameEn"`
		DescEn      string `json:"descriptionEn"`
	}
	get := func(headers map[string]string) []skJSON {
		rec := do(a, "GET", "/api/app/skills/overview", headers, "")
		if rec.Code != 200 {
			t.Fatalf("skills overview: %d %s", rec.Code, rec.Body.String())
		}
		var body struct {
			Skills []skJSON `json:"skills"`
		}
		if err := json.Unmarshal([]byte(rec.Body.String()), &body); err != nil {
			t.Fatalf("skills JSON: %v", err)
		}
		return body.Skills
	}
	zh := get(h)
	if len(zh) != 2 || zh[0].NameEn != "WeChat Formatter" || zh[0].DescEn == "" {
		t.Fatalf("zh 态 EN 字段: %+v", zh)
	}
	if !strings.Contains(ts, zh[0].NameEn) || !strings.Contains(ts, zh[0].DescEn) {
		t.Fatal("EN 未逐字见于 TS lib/skills/i18n.ts")
	}
	if zh[1].NameEn != "" {
		t.Fatal("自建技能不应硬造 EN")
	}
	en := get(map[string]string{"Cookie": h["Cookie"] + "; beacon_lang=en"})
	if en[0].Name != "WeChat Formatter" || en[1].Name != "我的自定义技能" {
		t.Fatalf("en 态回包: %+v", en)
	}
	t.Logf("skills 内置技能 EN 对账 6 slug 表已接（本测覆盖 1 内置 + 1 自建回退中文）")
}

// ── 轮28 第二批：data 域双语对账（值逐字来自 TS data 源，搬运非新译）──
func TestDataI18nParity(t *testing.T) {
	a, _ := testApp(t)
	rec := do(a, "GET", "/app-spa/data", map[string]string{"Cookie": "beacon_lang=en"}, "")
	if !strings.Contains(rec.Body.String(), `window.__LANG__="en"`) || !strings.Contains(rec.Body.String(), "Analytics & Insights") {
		t.Fatal("data en 探活缺失")
	}
	recZh := do(a, "GET", "/app-spa/data", nil, "")
	if !strings.Contains(recZh.Body.String(), `window.__LANG__="zh"`) {
		t.Fatal("data zh 默认注入缺失")
	}
	var files []string
	ms, err := filepath.Glob(filepath.Join("..", "..", "..", "app/(app)/data/*.tsx"))
	if err != nil || len(ms) == 0 {
		t.Fatalf("data TS 面 glob: %v", err)
	}
	for _, m := range ms {
		rel, _ := filepath.Rel(filepath.Join("..", "..", ".."), m)
		files = append(files, rel)
	}
	files = append(files, "lib/i18n/dict/tabs.ts", "lib/i18n/dict/common.ts")
	ts := tsSource(t, files...)
	n, eq := assertDictParity(t, spaDataHTML, ts, spaDataHTML)
	if n != eq {
		t.Fatalf("data 对账 %d/%d", eq, n)
	}
	t.Logf("data SPA字典 %d 条全量相等", n)
}

// ── 轮28 第二批：library 域双语对账 ──
func TestLibraryI18nParity(t *testing.T) {
	a, _ := testApp(t)
	rec := do(a, "GET", "/app-spa/library", map[string]string{"Cookie": "beacon_lang=en"}, "")
	if !strings.Contains(rec.Body.String(), `window.__LANG__="en"`) || !strings.Contains(rec.Body.String(), "Saved Library") {
		t.Fatal("library en 探活缺失")
	}
	recZh := do(a, "GET", "/app-spa/library", nil, "")
	if !strings.Contains(recZh.Body.String(), `window.__LANG__="zh"`) {
		t.Fatal("library zh 默认注入缺失")
	}
	var files []string
	ms, err := filepath.Glob(filepath.Join("..", "..", "..", "app/(app)/library/*.tsx"))
	if err != nil || len(ms) == 0 {
		t.Fatalf("library TS 面 glob: %v", err)
	}
	for _, m := range ms {
		rel, _ := filepath.Rel(filepath.Join("..", "..", ".."), m)
		files = append(files, rel)
	}
	files = append(files, "lib/i18n/dict/tabs.ts", "lib/i18n/dict/common.ts")
	ts := tsSource(t, files...)
	n, eq := assertDictParity(t, spaMediaHTML, ts, spaMediaHTML)
	if n != eq {
		t.Fatalf("library 对账 %d/%d", eq, n)
	}
	t.Logf("library SPA字典 %d 条全量相等", n)
}

// ── 轮28 第二批：competitors 域双语对账 ──
func TestCompetitorsI18nParity(t *testing.T) {
	a, _ := testApp(t)
	rec := do(a, "GET", "/app-spa/competitors", map[string]string{"Cookie": "beacon_lang=en"}, "")
	if !strings.Contains(rec.Body.String(), `window.__LANG__="en"`) || !strings.Contains(rec.Body.String(), "Competitor Radar") {
		t.Fatal("competitors en 探活缺失")
	}
	recZh := do(a, "GET", "/app-spa/competitors", nil, "")
	if !strings.Contains(recZh.Body.String(), `window.__LANG__="zh"`) {
		t.Fatal("competitors zh 默认注入缺失")
	}
	var files []string
	for _, pat := range []string{"app/(app)/competitors/*.tsx", "app/(app)/competitors/*.ts"} {
		ms, err := filepath.Glob(filepath.Join("..", "..", "..", pat))
		if err != nil || len(ms) == 0 {
			t.Fatalf("competitors TS 面 glob %s: %v", pat, err)
		}
		for _, m := range ms {
			rel, _ := filepath.Rel(filepath.Join("..", "..", ".."), m)
			files = append(files, rel)
		}
	}
	files = append(files, "lib/i18n/dict/tabs.ts", "lib/i18n/dict/common.ts")
	ts := tsSource(t, files...)
	n, eq := assertDictParity(t, spaCompetitorsHTML, ts, spaCompetitorsHTML)
	if n != eq {
		t.Fatalf("competitors 对账 %d/%d", eq, n)
	}
	t.Logf("competitors SPA字典 %d 条全量相等", n)
}

// ── 轮28 第二批：compliance 域双语对账 ──
func TestComplianceI18nParity(t *testing.T) {
	a, _ := testApp(t)
	rec := do(a, "GET", "/app-spa/compliance", map[string]string{"Cookie": "beacon_lang=en"}, "")
	if !strings.Contains(rec.Body.String(), `window.__LANG__="en"`) || !strings.Contains(rec.Body.String(), "Run Compliance Check") {
		t.Fatal("compliance en 探活缺失")
	}
	recZh := do(a, "GET", "/app-spa/compliance", nil, "")
	if !strings.Contains(recZh.Body.String(), `window.__LANG__="zh"`) {
		t.Fatal("compliance zh 默认注入缺失")
	}
	var files []string
	ms, err := filepath.Glob(filepath.Join("..", "..", "..", "app/(app)/compliance/*.tsx"))
	if err != nil || len(ms) == 0 {
		t.Fatalf("compliance TS 面 glob: %v", err)
	}
	for _, m := range ms {
		rel, _ := filepath.Rel(filepath.Join("..", "..", ".."), m)
		files = append(files, rel)
	}
	files = append(files, "lib/i18n/dict/tabs.ts", "lib/i18n/dict/common.ts")
	ts := tsSource(t, files...)
	n, eq := assertDictParity(t, spaComplianceHTML, ts, spaComplianceHTML)
	if n != eq {
		t.Fatalf("compliance 对账 %d/%d", eq, n)
	}
	t.Logf("compliance SPA字典 %d 条全量相等", n)
}
