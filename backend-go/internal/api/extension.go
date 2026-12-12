package api

import (
	"encoding/json"
	"math"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"iyunci.cn/beacon/internal/httpx"
	"iyunci.cn/beacon/internal/store"
)

// ── extension/desktop 域 ──
// 已迁：executor 脚本分发、self 自有回传（作品+账号级）、inspiration 灵感（无正文书签路径）。
// 闸门（501）：inspiration 带正文的 clip 摘要管线、analyze/assistant/questions（LLM/视频理解），见 stub 路由与 docs。

var platformNames = map[string]string{
	"douyin": "抖音", "xiaohongshu": "小红书", "wechat": "公众号", "bilibili": "B站", "shipinhao": "视频号",
	"x": "X", "youtube": "YouTube", "tiktok": "TikTok", "weibo": "微博", "zhihu": "知乎", "toutiao": "头条号", "baijiahao": "百家号", "kuaishou": "快手",
}

func (a *App) extStore(w http.ResponseWriter) (store.ExtensionStore, bool) {
	ss, ok := a.Store.(store.ExtensionStore)
	if !ok {
		notMigrated(w, "extension store")
		return nil, false
	}
	return ss, true
}

// ---------- executor ----------

var parserFile = map[string]string{"bilibili": "bilibili.js", "douyin": "douyin.js", "xiaohongshu": "xhs.js", "x": "x.js", "youtube": "youtube.js", "tiktok": "tiktok.js"}
var selfBackendPlatforms = map[string]bool{"shipinhao": true, "douyin": true, "xiaohongshu": true, "bilibili": true, "wechat": true}

func (a *App) readExtFile(rel string) (string, bool) {
	b, err := os.ReadFile(filepath.Join(a.Cfg.ExtensionDir, rel))
	return string(b), err == nil
}

func (a *App) executorGet(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	au, ok := a.requireIngest(w, r)
	if !ok {
		return
	}
	platform := r.URL.Query().Get("platform")
	kind := r.URL.Query().Get("kind")
	base := map[string]any{"ok": true, "loginWall": LoginWallFn, "loggedOut": LoggedOutFn, "collect": CollectFn, "readText": ReadTextFn, "pageRead": PageReadFn}
	if kind == "collect_self_backend" {
		if !selfBackendPlatforms[platform] {
			httpx.JSON(w, 400, map[string]any{"ok": false, "error": platform + " 没有创作者后台可回填"})
			return
		}
		files := []string{"common.js"}
		if platform == "wechat" {
			if _, ok := a.readExtFile("content/self-backend-wechat.js"); !ok {
				httpx.JSON(w, 400, map[string]any{"ok": false, "error": "这个发行版不带公众号后台模块（self-backend-wechat.js），公众号后台只能由官方发行版的插件回填"})
				return
			}
			files = append(files, "self-backend-wechat.js")
		}
		files = append(files, "self-backend.js")
		scripts := []string{ChromeShim}
		for _, f := range files {
			s, ok := a.readExtFile("content/" + f)
			if !ok {
				httpx.JSON(w, 400, map[string]any{"ok": false, "error": "读不到后台脚本：" + f})
				return
			}
			scripts = append(scripts, s)
		}
		base["scripts"] = scripts
		base["backendProbe"] = BackendProbeFn
		base["backendCollect"] = BackendCollectFn
		httpx.JSON(w, 200, base)
		return
	}
	if kind == "collect_competitor_recipe" || kind == "collect_self_recipe" {
		src, ok := a.readExtFile("tools/recipe-run.js")
		if !ok {
			httpx.JSON(w, 400, map[string]any{"ok": false, "error": "这个安装包里没有带配方执行器（extension/tools/recipe-run.js）"})
			return
		}
		ss, ok := a.extStore(w)
		if !ok {
			return
		}
		var recipe *store.ScrapeRecipeRow
		if platform != "" {
			recipe, _ = ss.PlatformRecipeFor(r.Context(), au.Workspace.TenantID, au.Workspace.ID, platform)
		}
		if recipe == nil {
			name := platform
			if name == "" {
				name = "这个平台"
			}
			httpx.JSON(w, 400, map[string]any{"ok": false, "error": name + " 没有内置配方"})
			return
		}
		base["scripts"] = []string{}
		base["recipeRun"] = "(recipe) => { window.__beaconRecipe = recipe; return (\n" + src + "\n); }"
		base["recipeReady"] = RecipeReadyFn
		base["recipe"] = recipeForExecutor(recipe)
		httpx.JSON(w, 200, base)
		return
	}
	if platform == "" {
		base["scripts"] = []string{}
		httpx.JSON(w, 200, base)
		return
	}
	file, ok := parserFile[platform]
	if !ok {
		httpx.JSON(w, 400, map[string]any{"ok": false, "error": platform + " 没有主页解析器，本机浏览器采不了这个平台"})
		return
	}
	common, ok1 := a.readExtFile("content/common.js")
	src, ok2 := a.readExtFile("content/" + file)
	if !ok1 || !ok2 {
		httpx.JSON(w, 400, map[string]any{"ok": false, "error": "这个安装包里没有带插件解析器文件（extension/content），本机浏览器采集用不了"})
		return
	}
	base["scripts"] = []string{ChromeShim, common, src}
	httpx.JSON(w, 200, base)
}

func recipeForExecutor(r *store.ScrapeRecipeRow) map[string]any {
	var rules any = []any{}
	_ = json.Unmarshal([]byte(r.RulesJSON), &rules)
	var opts any = map[string]any{}
	_ = json.Unmarshal([]byte(r.OptionsJSON), &opts)
	return map[string]any{"id": r.ID, "origin": r.Origin, "pathPattern": r.PathPattern, "status": r.Status, "version": r.Version, "rules": rules, "options": opts}
}

// ---------- self ----------

func isFinite(f float64) bool { return !math.IsInf(f, 0) && !math.IsNaN(f) }

func readCount(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		if isFinite(x) && x >= 0 {
			return math.Floor(x), true
		}
	case string:
		s := strings.TrimSpace(x)
		if s == "" {
			return 0, false
		}
		n, err := strconv.ParseFloat(s, 64)
		if err == nil && isFinite(n) && n >= 0 {
			return math.Floor(n), true
		}
	}
	return 0, false
}

func readRate(v any) (float64, bool) {
	n, err := toFloat(v)
	if err != nil || !isFinite(n) || n <= 0 || n > 100 {
		return 0, false
	}
	if n > 1 {
		n = n / 100
	}
	return math.Round(n*10000) / 10000, true
}

func toFloat(v any) (float64, error) {
	switch x := v.(type) {
	case float64:
		return x, nil
	case string:
		return strconv.ParseFloat(strings.TrimSpace(x), 64)
	}
	return 0, strconv.ErrSyntax
}

var metricKeys = []string{"views", "likes", "comments", "shares", "collects", "danmaku", "coins", "impressions"}

func cleanMetrics(raw map[string]any) map[string]any {
	out := map[string]any{}
	if raw == nil {
		return out
	}
	for _, k := range metricKeys {
		if n, ok := readCount(raw[k]); ok {
			out[k] = int64(n)
		}
	}
	if c, ok := readRate(raw["completion"]); ok {
		out["completion"] = c
	}
	if src, ok := raw["sources"].(map[string]any); ok {
		sources := map[string]float64{}
		for k, v := range src {
			name := strings.TrimSpace(k)
			if len([]rune(name)) > 20 {
				name = string([]rune(name)[:20])
			}
			if name == "" {
				continue
			}
			if rate, ok := readRate(v); ok {
				sources[name] = rate
			}
			if len(sources) >= 12 {
				break
			}
		}
		if len(sources) > 0 {
			out["sources"] = sources
		}
	}
	return out
}

func parsePublishedAt(v any) *time.Time {
	if v == nil {
		return nil
	}
	var n float64
	var isNum bool
	switch x := v.(type) {
	case float64:
		n, isNum = x, true
	case string:
		if f, err := strconv.ParseFloat(strings.TrimSpace(x), 64); err == nil && strings.TrimSpace(x) != "" {
			n, isNum = f, true
		} else {
			for _, layout := range []string{time.RFC3339, "2006-01-02 15:04:05", "2006-01-02"} {
				if d, err := time.Parse(layout, strings.TrimSpace(x)); err == nil {
					return &d
				}
			}
			return nil
		}
	}
	if !isNum {
		return nil
	}
	ms := n
	if ms <= 1e12 {
		ms = ms * 1000
	}
	d := time.UnixMilli(int64(ms))
	return &d
}

type selfBody struct {
	Platform     string           `json:"platform"`
	Handle       *string          `json:"handle"`
	AccountID    *string          `json:"accountId"`
	Channel      *string          `json:"channel"`
	Posts        []map[string]any `json:"posts"`
	DailyStats   []map[string]any `json:"dailyStats"`
	Audience     map[string]any   `json:"audience"`
	FollowersVia *string          `json:"followersVia"`
	raw          map[string]any
}

func (a *App) selfGet(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	au, ok := a.requireIngest(w, r)
	if !ok {
		return
	}
	httpx.CORS(w)
	httpx.JSON(w, 200, map[string]any{"ok": true, "workspace": au.Workspace.Name})
}

func (a *App) selfPost(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	au, ok := a.requireIngest(w, r)
	if !ok {
		return
	}
	var raw map[string]any
	if err := json.NewDecoder(r.Body).Decode(&raw); err != nil {
		httpx.CORS(w)
		httpx.JSON(w, 400, map[string]any{"ok": false, "error": "invalid json"})
		return
	}
	postsRaw, hasPostsArr := raw["posts"].([]any)
	hasPosts := hasPostsArr && len(postsRaw) > 0
	_, hasDaily := raw["dailyStats"]
	_, hasAud := raw["audience"]
	hasAccount := hasDaily || hasAud
	if !hasPosts && !hasAccount {
		httpx.CORS(w)
		httpx.JSON(w, 400, map[string]any{"ok": false, "error": "数据格式不合法：posts / dailyStats / audience 至少要有一块"})
		return
	}
	ss, ok := a.extStore(w)
	if !ok {
		return
	}
	platform, _ := raw["platform"].(string)
	out := map[string]any{"ok": true}
	if hasPosts {
		if _, ok := platformNames[platform]; !ok {
			httpx.CORS(w)
			httpx.JSON(w, 400, map[string]any{"ok": false, "error": "数据格式不合法：未知平台"})
			return
		}
		if len(postsRaw) > 50 {
			httpx.CORS(w)
			httpx.JSON(w, 400, map[string]any{"ok": false, "error": "数据格式不合法：posts 最多 50 条"})
			return
		}
		var posts []store.OwnPost
		for _, item := range postsRaw {
			m, _ := item.(map[string]any)
			if m == nil {
				httpx.CORS(w)
				httpx.JSON(w, 400, map[string]any{"ok": false, "error": "数据格式不合法：posts 元素必须是对象"})
				return
			}
			pid, _ := m["platformItemId"].(string)
			if pid == "" || len(pid) > 128 {
				httpx.CORS(w)
				httpx.JSON(w, 400, map[string]any{"ok": false, "error": "数据格式不合法：platformItemId 不能为空"})
				return
			}
			var title *string
			if tv, ok := m["title"].(string); ok {
				if len([]rune(tv)) > 300 {
					httpx.CORS(w)
					httpx.JSON(w, 400, map[string]any{"ok": false, "error": "数据格式不合法：title 过长"})
					return
				}
				title = &tv
			}
			metricsRaw, _ := m["metrics"].(map[string]any)
			posts = append(posts, store.OwnPost{PlatformItemID: pid, Title: title, PublishedAt: parsePublishedAt(m["publishedAt"]), Metrics: cleanMetrics(metricsRaw)})
		}
		accounts, err := ss.WorkspaceAccounts(r.Context(), au.Workspace.ID)
		if err != nil {
			httpx.CORS(w)
			httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
			return
		}
		if len(accounts) == 0 {
			httpx.CORS(w)
			httpx.JSON(w, 404, map[string]any{"ok": false, "error": "工作区还没有创作账号，无法回填", "code": "no_account"})
			return
		}
		target, errMsg, code := resolveTargetAccount(raw, platform, accounts)
		if code != "" {
			status := 400
			if code == "no_account" {
				status = 404
			}
			httpx.CORS(w)
			httpx.JSON(w, status, map[string]any{"ok": false, "error": errMsg, "code": code})
			return
		}
		channel := "plugin_home"
		if c, ok := raw["channel"].(string); ok && (c == "plugin_home" || c == "plugin_backend" || c == "local_browser" || c == "desktop") {
			channel = c
		}
		res, err := ss.IngestOwnPosts(r.Context(), au.Workspace.ID, platform, target, posts, channel)
		if err != nil {
			httpx.CORS(w)
			httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
			return
		}
		out["updated"], out["created"], out["skipped"] = res.Updated, res.Created, res.Skipped
		if res.Moved > 0 {
			out["moved"] = res.Moved
		}
		if res.TargetName != "" {
			out["targetAccount"] = map[string]any{"id": res.TargetID, "name": res.TargetName}
		}
	}
	if hasAccount {
		accountID, err := ss.ResolveDefaultAccount(r.Context(), au.Workspace.ID, strPtrOrNil(raw["accountId"]))
		if err != nil || accountID == "" {
			msg := "工作区还没有创作账号，无法回填"
			if raw["accountId"] != nil {
				msg = "插件里绑定的账号不在这个工作区（可能已被删除）——请到插件里重新选择要回填的账号"
			}
			httpx.CORS(w)
			httpx.JSON(w, 404, map[string]any{"ok": false, "error": msg, "code": "no_account"})
			return
		}
		stats, aud, ferr := cleanOwnAccount(raw)
		if ferr != "" {
			httpx.CORS(w)
			httpx.JSON(w, 400, map[string]any{"ok": false, "error": "数据格式不合法：" + ferr})
			return
		}
		// 粉丝量级闸（纯判定，与 TS followersJumpRejected 一致；运维告警旁路未迁，见 docs）
		rejected := false
		var healthNote *string
		if incoming := firstFollowers(stats); incoming != nil {
			if prev, _ := ss.PrevFollowers(r.Context(), accountID, platform); prev != nil && followersJumpRejected(*prev, *incoming) {
				rejected = true
				s := "粉丝数量级突变，本次不覆盖"
				healthNote = &s
			}
		}
		n, written, err := ss.IngestOwnAccount(r.Context(), accountID, platform, stats, aud, rejected, healthNote)
		if err != nil {
			httpx.CORS(w)
			httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
			return
		}
		out["account"] = map[string]any{"dailyStats": n, "audience": written}
	}
	httpx.CORS(w)
	httpx.JSON(w, 200, out)
}

func strPtrOrNil(v any) *string {
	if s, ok := v.(string); ok && s != "" {
		return &s
	}
	return nil
}

func firstFollowers(stats []store.DailyStat) *int {
	for _, s := range stats {
		if s.Followers != nil {
			return s.Followers
		}
	}
	return nil
}

// followersJumpRejected 与 TS 一致：暴跌 100 倍一律拦；暴涨仅大号（prev>=1000）拦。
func followersJumpRejected(prev, next int) bool {
	if prev <= 0 || next <= 0 {
		return false
	}
	if next < prev && float64(prev)/float64(next) >= 100 {
		return true
	}
	if next > prev && prev >= 1000 && float64(next)/float64(prev) >= 100 {
		return true
	}
	return false
}

func resolveTargetAccount(raw map[string]any, platform string, accounts []store.Account) (string, string, string) {
	if bound := strPtrOrNil(raw["accountId"]); bound != nil {
		for _, a := range accounts {
			if a.ID == *bound {
				if a.Platform != platform && a.Platform != "multi" {
					return "", "插件里绑定的是「" + platformLabel(a.Platform) + " · " + a.Name + "」，但这一页是「" + platformLabel(platform) + "」的数据。数据看板按账号分开看，挂错账号你在页面上就再也找不到它了——请先在插件里切到对应账号再回填。", "no_account_for_platform"
				}
				return a.ID, "", ""
			}
		}
		return "", "插件里绑定的账号不在这个工作区（可能已被删除或换了工作区）——请到插件里重新选择要回填的账号", "no_account"
	}
	// pickAccountFor 优先级：同平台活跃 → 同平台任意 → multi 活跃 → multi 任意
	for _, wantActive := range []bool{true, false} {
		for _, a := range accounts {
			if a.Platform == platform && (!wantActive || a.Status == "active") {
				return a.ID, "", ""
			}
		}
	}
	for _, wantActive := range []bool{true, false} {
		for _, a := range accounts {
			if a.Platform == "multi" && (!wantActive || a.Status == "active") {
				return a.ID, "", ""
			}
		}
	}
	return "", "工作区里还没有「" + platformLabel(platform) + "」账号，先建一个再回填（数据看板按账号分开看，挂到别的平台账号上你就看不到了）", "no_account_for_platform"
}

func platformLabel(p string) string {
	if n, ok := platformNames[p]; ok {
		return n
	}
	return p
}

func cleanOwnAccount(raw map[string]any) ([]store.DailyStat, *store.AudienceBuckets, string) {
	var stats []store.DailyStat
	if arr, ok := raw["dailyStats"].([]any); ok {
		if len(arr) > 90 {
			return nil, nil, "dailyStats 最多 90 条"
		}
		for _, item := range arr {
			m, _ := item.(map[string]any)
			if m == nil {
				return nil, nil, "dailyStats 元素必须是对象"
			}
			date, _ := m["date"].(string)
			if !validDate(date) {
				return nil, nil, "date 必须是 YYYY-MM-DD"
			}
			st := store.DailyStat{Date: date}
			for _, f := range []struct {
				key string
				dst **int
				neg bool
			}{{"followers", &st.Followers, false}, {"followerDelta", &st.FollowerDelta, true}, {"views", &st.Views, false}, {"interactions", &st.Interactions, false}} {
				if v, present := m[f.key]; present && v != nil {
					n, ok := v.(float64)
					if !ok || math.Trunc(n) != n || n > 2_000_000_000 || (!f.neg && n < 0) || (f.neg && n < -2_000_000_000) {
						return nil, nil, f.key + " 不合法"
					}
					iv := int(n)
					*f.dst = &iv
				}
			}
			stats = append(stats, st)
		}
	}
	var aud *store.AudienceBuckets
	if am, ok := raw["audience"].(map[string]any); ok {
		aud = &store.AudienceBuckets{Gender: readBuckets(am["gender"]), Age: readBuckets(am["age"]), Region: readBuckets(am["region"]), Interest: readBuckets(am["interest"])}
	}
	return stats, aud, ""
}

func validDate(s string) bool {
	if len(s) != 10 {
		return false
	}
	_, err := time.Parse("2006-01-02", s)
	return err == nil
}

func readBuckets(v any) map[string]float64 {
	out := map[string]float64{}
	m, ok := v.(map[string]any)
	if !ok {
		return out
	}
	for k, val := range m {
		name := strings.TrimSpace(k)
		if len([]rune(name)) > 20 {
			name = string([]rune(name)[:20])
		}
		if name == "" {
			continue
		}
		if rate, ok := readRate(val); ok {
			out[name] = rate
		}
		if len(out) >= 20 {
			break
		}
	}
	return out
}

// ---------- inspiration ----------

func (a *App) inspirationPost(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	au, ok := a.requireIngest(w, r)
	if !ok {
		return
	}
	var raw map[string]any
	if err := json.NewDecoder(r.Body).Decode(&raw); err != nil {
		httpx.CORS(w)
		httpx.JSON(w, 400, map[string]any{"ok": false, "error": "invalid json"})
		return
	}
	// 带正文（>=120 字）走资讯库 clip 摘要管线（LLM 真调用后落 clip，见 clipSummarize）。
	if c, ok := raw["content"].(string); ok && len(strings.TrimSpace(c)) >= 120 {
		a.clipSummarize(w, r, au, strings.TrimSpace(strOf(raw["title"])), c, strOf(raw["url"]), strOf(raw["author"]), strOf(raw["platform"]), strOf(raw["note"]))
		return
	}
	title := strings.TrimSpace(strOf(raw["title"]))
	if title == "" || len([]rune(title)) > 200 {
		httpx.CORS(w)
		httpx.JSON(w, 400, map[string]any{"ok": false, "error": "数据格式不合法：标题不能为空"})
		return
	}
	in := store.Inspiration{WorkspaceID: au.Workspace.ID, Title: title, Source: "plugin"}
	if s := strOf(raw["source"]); s != "" {
		if s != "plugin" && s != "manual" && s != "comment" && s != "rival-comment" && s != "clip" {
			httpx.CORS(w)
			httpx.JSON(w, 400, map[string]any{"ok": false, "error": "数据格式不合法：source 不合法"})
			return
		}
		in.Source = s
	}
	if u := strOf(raw["url"]); u != "" {
		if _, err := url.ParseRequestURI(u); err != nil || len(u) > 500 {
			httpx.CORS(w)
			httpx.JSON(w, 400, map[string]any{"ok": false, "error": "数据格式不合法：url 不合法"})
			return
		}
		in.URL = &u
	}
	if p := strOf(raw["platform"]); p != "" {
		if _, ok := platforms[p]; !ok {
			httpx.CORS(w)
			httpx.JSON(w, 400, map[string]any{"ok": false, "error": "数据格式不合法：未知平台"})
			return
		}
		in.Platform = &p
	}
	in.Note = strPtrOrNil(raw["note"])
	in.Author = strPtrOrNil(raw["author"])
	if arr, ok := raw["tags"].([]any); ok {
		if len(arr) > 8 {
			httpx.CORS(w)
			httpx.JSON(w, 400, map[string]any{"ok": false, "error": "数据格式不合法：tags 最多 8 个"})
			return
		}
		for _, t := range arr {
			s := strings.TrimSpace(strOf(t))
			if s != "" && len([]rune(s)) <= 24 {
				in.Tags = append(in.Tags, s)
			}
		}
	}
	if in.Tags == nil {
		in.Tags = []string{}
	}
	ss, ok := a.extStore(w)
	if !ok {
		return
	}
	id, dup, total, err := ss.IngestInspiration(r.Context(), au.Workspace.ID, in)
	if err != nil {
		httpx.CORS(w)
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
		return
	}
	httpx.CORS(w)
	httpx.JSON(w, 200, map[string]any{"ok": true, "id": id, "duplicate": dup, "total": total})
}

func strOf(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}
