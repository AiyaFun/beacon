package api

import (
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"iyunci.cn/beacon/internal/httpx"
	"iyunci.cn/beacon/internal/store"
)

// ── parser 规则包/失效上报 + recipe 配方通道 ──
// 已迁：parser GET 规则包、POST 失效样本（服务端再脱敏+指纹合并）、recipe GET 清单（含内置播种）、
//       POST result（连续失败转 broken）、POST data（origin 复验+停采闸+ScrapeRecord 落库）。
// 闸门：recipe learn（骨架→规则学习含模型推断）与 parser 首次样本的 autoAdopt 自动诊断（LLM）未迁，
//       learn 回 501；data 里内置平台配方的行映射（platform-map 进竞对/自有库）未迁，回 mapped:null 并在 docs 标注。
//       parser 首次样本的运维告警旁路未迁（留证本身已落库）。

const maxSkeletonChars = 20000
const maxScreenshotChars = 150000

var parserScopes = map[string]bool{"rival": true, "self": true, "publish": true, "comments": true}

func (a *App) parserGet(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	if _, ok := a.requireIngest(w, r); !ok {
		return
	}
	ss, ok := a.extStore(w)
	if !ok {
		return
	}
	rules, ver, err := ss.ActiveParserRules(r.Context())
	if err != nil {
		httpx.CORS(w)
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
		return
	}
	if rules == nil {
		rules = []store.ParserRule{}
	}
	httpx.CORS(w)
	httpx.JSON(w, 200, map[string]any{"ok": true, "version": ver, "rules": rules})
}

// ---------- 骨架脱敏（与 TS sanitizeSkeleton/textShape 逐项对齐） ----------

var ariaRoles = map[string]bool{}
var allowedAttrRe = regexp.MustCompile(`^(data-[\w-]+|aria-[\w-]+|role|type|id)$`)
var testIDRe = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]{2,39}$`)
var testIDTailNumRe = regexp.MustCompile(`[-_]\d+$`)

func init() {
	for _, r := range []string{"alert", "article", "banner", "button", "cell", "checkbox", "columnheader", "combobox", "complementary", "contentinfo", "dialog", "feed", "figure", "form", "grid", "gridcell", "group", "heading", "img", "link", "list", "listbox", "listitem", "main", "menu", "menubar", "menuitem", "navigation", "none", "option", "presentation", "progressbar", "radio", "radiogroup", "region", "row", "rowgroup", "rowheader", "search", "searchbox", "separator", "slider", "spinbutton", "status", "switch", "tab", "table", "tablist", "tabpanel", "textbox", "timer", "toolbar", "tooltip", "tree", "treegrid", "treeitem"} {
		ariaRoles[r] = true
	}
}

var shapeRe = regexp.MustCompile(`(\d+(?:\.\d+)?)|([\x{4e00}-\x{9fa5}]+)|([A-Za-z]{3,})`)

func textShape(raw string) string {
	t := strings.TrimSpace(raw)
	if t == "" {
		return ""
	}
	out := shapeRe.ReplaceAllStringFunc(t, func(m string) string {
		sub := shapeRe.FindStringSubmatch(m)
		if sub[1] != "" {
			return "NUM"
		}
		if sub[2] != "" {
			if len([]rune(sub[2])) <= 2 {
				return sub[2]
			}
			return "CJK"
		}
		if sub[3] == "NUM" || sub[3] == "CJK" || sub[3] == "EN" {
			return sub[3]
		}
		return "EN"
	})
	if len([]rune(out)) > 24 {
		out = string([]rune(out)[:24])
	}
	return out
}

func sanitizeSkeleton(raw any, depth int) map[string]any {
	if raw == nil || depth > 8 {
		return nil
	}
	m, ok := raw.(map[string]any)
	if !ok {
		return nil
	}
	tag := strings.ToLower(strOf(m["tag"]))
	if len(tag) > 20 {
		tag = tag[:20]
	}
	if tag == "" || !regexp.MustCompile(`^[a-z][a-z0-9-]*$`).MatchString(tag) {
		return nil
	}
	out := map[string]any{"tag": tag}
	if arr, ok := m["cls"].([]any); ok {
		var cls []string
		for _, c := range arr {
			if s, ok := c.(string); ok {
				if len(s) > 40 {
					s = s[:40]
				}
				cls = append(cls, s)
			}
			if len(cls) >= 8 {
				break
			}
		}
		if len(cls) > 0 {
			out["cls"] = cls
		}
	}
	if arr, ok := m["attrs"].([]any); ok {
		var attrs []string
		for _, c := range arr {
			if s, ok := c.(string); ok && allowedAttrRe.MatchString(s) {
				attrs = append(attrs, s)
			}
			if len(attrs) >= 8 {
				break
			}
		}
		if len(attrs) > 0 {
			out["attrs"] = attrs
		}
	}
	if role := strings.ToLower(strings.TrimSpace(strOf(m["role"]))); ariaRoles[role] {
		out["role"] = role
	}
	if tid := strings.TrimSpace(strOf(m["tid"])); testIDRe.MatchString(tid) && !testIDTailNumRe.MatchString(tid) {
		out["tid"] = tid
	}
	shape := ""
	if s := strOf(m["shape"]); s != "" {
		shape = textShape(s)
	} else if s := strOf(m["text"]); s != "" {
		shape = textShape(s)
	} else if arr, ok := m["text"].([]any); ok {
		var parts []string
		for _, t := range arr {
			if s, ok := t.(string); ok && s != "" {
				parts = append(parts, s)
			}
			if len(parts) >= 3 {
				break
			}
		}
		if len(parts) > 0 {
			shape = textShape(strings.Join(parts, " "))
		}
	}
	if shape != "" {
		out["shape"] = shape
	}
	if arr, ok := m["children"].([]any); ok {
		var kids []map[string]any
		for _, c := range arr {
			if k := sanitizeSkeleton(c, depth+1); k != nil {
				kids = append(kids, k)
			}
			if len(kids) >= 20 {
				break
			}
		}
		if len(kids) > 0 {
			out["children"] = kids
		}
	}
	return out
}

var screenshotRe = regexp.MustCompile(`^data:image/(jpeg|png|webp);base64,[A-Za-z0-9+/=]+$`)

func vetScreenshot(raw any) string {
	s, ok := raw.(string)
	if !ok || s == "" || len(s) > maxScreenshotChars {
		return ""
	}
	if !screenshotRe.MatchString(s) {
		return ""
	}
	return s
}

func (a *App) parserPost(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	au, ok := a.requireIngest(w, r)
	if !ok {
		return
	}
	raw, _ := io.ReadAll(io.LimitReader(r.Body, maxSkeletonChars*3+maxScreenshotChars+8000+1024))
	if len(raw) > maxSkeletonChars*3+maxScreenshotChars+8000 {
		httpx.CORS(w)
		httpx.JSON(w, 413, map[string]any{"ok": false, "error": "结构样本太大"})
		return
	}
	var body map[string]any
	if err := json.Unmarshal(raw, &body); err != nil {
		httpx.CORS(w)
		httpx.JSON(w, 400, map[string]any{"ok": false, "error": "invalid json"})
		return
	}
	platform := strOf(body["platform"])
	scope := strOf(body["scope"])
	field := strOf(body["field"])
	if platform == "" || len(platform) > 30 {
		if _, ok := platformNames[platform]; !ok {
			httpx.CORS(w)
			httpx.JSON(w, 400, map[string]any{"ok": false, "error": "样本格式不对"})
			return
		}
	}
	if _, ok := platformNames[platform]; !ok || !parserScopes[scope] || field == "" || len([]rune(field)) > 40 {
		httpx.CORS(w)
		httpx.JSON(w, 400, map[string]any{"ok": false, "error": "样本格式不对"})
		return
	}
	skeletonJSON := ""
	if node := sanitizeSkeleton(body["skeleton"], 0); node != nil {
		b, _ := json.Marshal(node)
		if len(b) > maxSkeletonChars {
			b = b[:maxScreenshotChars-maxScreenshotChars+maxSkeletonChars] // 截断（TS 同口径 slice）
			b = b[:maxSkeletonChars]
		}
		skeletonJSON = string(b)
	}
	ss, ok := a.extStore(w)
	if !ok {
		return
	}
	// 注：TS 在首次样本后 fire-and-forget 触发 autoAdoptIncident（LLM 诊断），Go 版未迁，该旁路不触发；样本留证已完成。
	id, created, err := ss.RecordParserIncident(r.Context(), au.Workspace.ID, platform, scope, field, skeletonJSON, vetScreenshot(body["screenshot"]), strings.TrimSpace(strOf(body["note"])))
	if err != nil {
		httpx.CORS(w)
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
		return
	}
	httpx.CORS(w)
	httpx.JSON(w, 200, map[string]any{"ok": true, "incidentId": id, "first": created})
}

// ---------- recipe ----------

func parseOptions(raw string) map[string]any {
	var m map[string]any
	if err := json.Unmarshal([]byte(raw), &m); err != nil || m == nil {
		return map[string]any{}
	}
	return m
}
func parseRules(raw string) []any {
	var arr []any
	if err := json.Unmarshal([]byte(raw), &arr); err != nil || arr == nil {
		return []any{}
	}
	return arr
}

func (a *App) recipeGet(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	au, ok := a.requireIngest(w, r)
	if !ok {
		return
	}
	ss, ok := a.extStore(w)
	if !ok {
		return
	}
	_ = ss.EnsurePlatformRecipes(r.Context(), au.Workspace.TenantID, au.Workspace.ID) // 播种失败不阻断用户配方（TS 同口径）
	rows, err := ss.ListScrapeRecipes(r.Context(), au.Workspace.ID)
	if err != nil {
		httpx.CORS(w)
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
		return
	}
	out := []map[string]any{}
	for _, row := range rows {
		out = append(out, map[string]any{"id": row.ID, "name": row.Name, "origin": row.Origin, "pathPattern": row.PathPattern, "status": row.Status, "version": row.Version, "platformKey": row.PlatformKey, "options": parseOptions(row.OptionsJSON), "rules": parseRules(row.RulesJSON)})
	}
	httpx.CORS(w)
	httpx.JSON(w, 200, map[string]any{"ok": true, "recipes": out})
}

var valueKeyRe = regexp.MustCompile(`^f\d{1,2}$`)

// sanitizeValues 与 TS 一致：key 只收 f1..f12 形状、单值 200 字符、总预算 4000。
func sanitizeValues(raw map[string]any) map[string]string {
	out := map[string]string{}
	budget := 4000
	// Go map 顺序随机；TS 按 Object.entries 插入序。预算截断在极端多键时结果可能不同序，但键集上限 f1..f99 且插件只发 f1..f12，影响仅在超预算边角（已在 docs 标注）。
	keys := make([]string, 0, len(raw))
	for k := range raw {
		keys = append(keys, k)
	}
	// 按 f 数字序稳定处理
	for i := 0; i < len(keys); i++ {
		for j := i + 1; j < len(keys); j++ {
			if keys[j] < keys[i] {
				keys[i], keys[j] = keys[j], keys[i]
			}
		}
	}
	for _, k := range keys {
		v, ok := raw[k].(string)
		if !ok || v == "" || !valueKeyRe.MatchString(k) {
			continue
		}
		if len([]rune(v)) > 200 {
			v = string([]rune(v)[:200])
		}
		if len(v)+len(k)+6 > budget {
			break
		}
		budget -= len(v) + len(k) + 6
		out[k] = v
	}
	return out
}

func sanitizeRows(raw []any) []map[string]string {
	out := []map[string]string{}
	budget := 32000
	for _, item := range raw {
		if len(out) >= 50 {
			break
		}
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		row := sanitizeValues(m)
		if len(row) == 0 {
			continue
		}
		b, _ := json.Marshal(row)
		if len(b)+1 > budget {
			break
		}
		budget -= len(b) + 1
		out = append(out, row)
	}
	return out
}

func (a *App) recipePost(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	au, ok := a.requireIngest(w, r)
	if !ok {
		return
	}
	raw, _ := io.ReadAll(io.LimitReader(r.Body, maxSkeletonChars*3+8000+1024))
	if len(raw) > maxSkeletonChars*3+8000 {
		httpx.CORS(w)
		httpx.JSON(w, 413, map[string]any{"ok": false, "error": "结构样本太大"})
		return
	}
	var body map[string]any
	if err := json.Unmarshal(raw, &body); err != nil {
		httpx.CORS(w)
		httpx.JSON(w, 400, map[string]any{"ok": false, "error": "invalid json"})
		return
	}
	kind := strOf(body["kind"])
	recipeID := strOf(body["recipeId"])
	if (kind != "learn" && kind != "result" && kind != "data") || recipeID == "" || len(recipeID) > 40 {
		httpx.CORS(w)
		httpx.JSON(w, 400, map[string]any{"ok": false, "error": "格式不对"})
		return
	}
	ss, ok := a.extStore(w)
	if !ok {
		return
	}
	owned, _ := ss.GetScrapeRecipe(r.Context(), au.Workspace.ID, recipeID)
	if owned == nil {
		httpx.CORS(w)
		httpx.JSON(w, 404, map[string]any{"ok": false, "error": "找不到这个配方"})
		return
	}
	// 停采闸：三种 kind 全拦（TS 同口径）
	stopped, err := ss.SiteRemovalRequested(r.Context(), owned.Origin)
	if err != nil {
		httpx.CORS(w)
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
		return
	}
	if stopped {
		httpx.CORS(w)
		httpx.JSON(w, 403, map[string]any{"ok": false, "error": "这个站点的权利人已要求停止采集"})
		return
	}
	switch kind {
	case "learn":
		// 骨架→规则学习：LLM 推断选择器规则（逐 token 验证由插件在页面侧执行后回 result）。
		a.parserLearn(w, r, au, body)
		return
	case "result":
		okVal, isBool := body["ok"].(bool)
		if !isBool {
			httpx.CORS(w)
			httpx.JSON(w, 400, map[string]any{"ok": false, "error": "格式不对"})
			return
		}
		status, relearn, err := ss.RecordScrapeResult(r.Context(), au.Workspace.ID, recipeID, okVal)
		if err != nil {
			httpx.CORS(w)
			httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
			return
		}
		httpx.CORS(w)
		httpx.JSON(w, 200, map[string]any{"ok": true, "status": status, "shouldRelearn": relearn})
		return
	default: // data
		rawURL := strOf(body["url"])
		if len(rawURL) > 500 {
			httpx.CORS(w)
			httpx.JSON(w, 400, map[string]any{"ok": false, "error": "格式不对"})
			return
		}
		u, err := url.Parse(rawURL)
		if err != nil || u.Scheme+"://"+u.Host != owned.Origin {
			httpx.CORS(w)
			httpx.JSON(w, 400, map[string]any{"ok": false, "error": "网址不属于这个配方的站点"})
			return
		}
		valuesRaw, _ := body["values"].(map[string]any)
		values := sanitizeValues(valuesRaw)
		rowsRaw, _ := body["rows"].([]any)
		rows := sanitizeRows(rowsRaw)
		want := 0
		if f, ok := body["want"].(float64); ok {
			want = int(f)
		}
		saved, got, rowCount, _ := ss.SaveScrapeRecord(r.Context(), owned.TenantID, au.Workspace.ID, recipeID, rawURL, values, rows, want)
		// 内置平台配方的行映射（platform-map）未迁：ScrapeRecord 已落库，mapped 明示为 null（见 docs），不假装已进竞对/自有库。
		resp := map[string]any{"ok": true, "saved": saved, "got": got, "rows": rowCount}
		if owned.PlatformKey != nil {
			resp["mapped"] = nil
		}
		httpx.CORS(w)
		httpx.JSON(w, 200, resp)
		return
	}
}
