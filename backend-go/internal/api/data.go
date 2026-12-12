package api

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"iyunci.cn/beacon/internal/httpx"
	"iyunci.cn/beacon/internal/store"
)

// ── data 域 ──
// 已迁：backfill、update-metrics、attach-url、import（CSV）、export（publish/snapshot CSV）。
// 旁路未迁：learnFromPerformance 学习（backfill/update 调用处）不触发，见 docs。
// 闸门（501）：generate-review（LLM 复盘）。

func cleanNum(v any) int {
	f, ok := v.(float64)
	if !ok || math.IsNaN(f) || math.IsInf(f, 0) || f <= 0 {
		return 0
	}
	return int(math.Round(f))
}

func parseMetricsJSON(s string) map[string]any {
	m := map[string]any{}
	_ = json.Unmarshal([]byte(s), &m)
	return m
}
func metricsJSON(m map[string]any) string {
	b, _ := json.Marshal(m)
	return string(b)
}

func (a *App) dataBackfill(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireAction(w, s, "content.publish") {
		return
	}
	if s.AccountID == "" {
		httpx.JSON(w, 200, map[string]any{"ok": false, "error": "未选择账号"})
		return
	}
	var body struct {
		Platform      string  `json:"platform"`
		Views         float64 `json:"views"`
		Likes         float64 `json:"likes"`
		FromRecommend bool    `json:"fromRecommend"`
		URL           *string `json:"url"`
		AigcConfirmed *bool   `json:"aigcConfirmed"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	if body.AigcConfirmed == nil || !*body.AigcConfirmed {
		httpx.JSON(w, 200, map[string]any{"ok": false, "error": "请先确认「AI 使用声明」后再登记"})
		return
	}
	v := 0
	if body.Views > 0 {
		v = int(math.Round(body.Views))
	}
	l := 0
	if body.Likes > 0 {
		l = int(math.Round(body.Likes))
	}
	var warnings []string
	var itemID *string
	if body.URL != nil && strings.TrimSpace(*body.URL) != "" {
		id, warn := resolvePlatformItemID(*body.URL, body.Platform)
		if warn != "" && id == "" {
			// TS：解析失败时 warning 是「…（已登记，但…）」整句；平台不一致同理。不一致/失败均不带 ID。
			// 区分：resolve 返回 id=="" 时 warn 已含说明
			warnings = append(warnings, warn)
		}
		if id != "" {
			itemID = &id
		}
	} else {
		warnings = append(warnings, "未填发布链接，未解析出作品 ID，这条记录的数据自动回流将不可用（需手动回填）。")
	}
	ss, ok := a.webAppStore(w)
	if !ok {
		return
	}
	var existing *store.PublishRec
	if itemID != nil {
		existing, _ = ss.DataFindByItemID(r.Context(), s.AccountID, *itemID)
	}
	merged := map[string]any{}
	if existing != nil {
		merged = parseMetricsJSON(existing.Metrics)
	}
	merged["views"] = v
	merged["likes"] = l
	mj := metricsJSON(merged)
	var id string
	var err error
	if existing != nil {
		id = existing.ID
		err = ss.DataUpdateRecordMetrics(r.Context(), id, mj)
	} else {
		id, err = ss.DataCreateRecord(r.Context(), store.PublishRec{AccountID: s.AccountID, Platform: body.Platform, PlatformItemID: itemID, NeedsBackfill: itemID == nil, FromRecommend: body.FromRecommend, Metrics: mj})
	}
	if err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
		return
	}
	_ = ss.DataAddSnapshot(r.Context(), id, mj)
	resp := map[string]any{"ok": true, "id": id}
	if itemID != nil {
		resp["platformItemId"] = *itemID
	}
	if len(warnings) > 0 {
		resp["warning"] = strings.Join(warnings, " ")
	}
	httpx.JSON(w, 200, resp)
}

func (a *App) dataUpdateMetrics(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireAction(w, s, "content.publish") {
		return
	}
	var body struct {
		PublishID  string   `json:"publishId"`
		Views      *float64 `json:"views"`
		Likes      *float64 `json:"likes"`
		Comments   *float64 `json:"comments"`
		Shares     *float64 `json:"shares"`
		Collects   *float64 `json:"collects"`
		Completion *float64 `json:"completion"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	ss, ok := a.webAppStore(w)
	if !ok {
		return
	}
	rec, _ := ss.DataGetRecord(r.Context(), s.AccountID, body.PublishID)
	if rec == nil {
		httpx.JSON(w, 200, map[string]any{"ok": false, "error": "记录不存在"})
		return
	}
	clean := func(p *float64) int {
		if p == nil || math.IsNaN(*p) || math.IsInf(*p, 0) || *p <= 0 {
			return 0
		}
		return int(math.Round(*p))
	}
	metrics := parseMetricsJSON(rec.Metrics)
	metrics["views"] = clean(body.Views)
	metrics["likes"] = clean(body.Likes)
	metrics["comments"] = clean(body.Comments)
	metrics["shares"] = clean(body.Shares)
	metrics["collects"] = clean(body.Collects)
	if body.Completion != nil && *body.Completion > 0 {
		c := *body.Completion
		if c > 1 {
			c = math.Min(1, c/100)
		}
		metrics["completion"] = c
	}
	if metrics["views"] == 0 {
		httpx.JSON(w, 200, map[string]any{"ok": false, "error": "播放量必填"})
		return
	}
	mj := metricsJSON(metrics)
	if err := ss.DataUpdateRecordMetrics(r.Context(), rec.ID, mj); err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
		return
	}
	_ = ss.DataAddSnapshot(r.Context(), rec.ID, mj)
	// TS 还回 insights（learnFromPerformance 产物）；学习未迁，回空数组明示而非编造。
	httpx.JSON(w, 200, map[string]any{"ok": true, "insights": []any{}})
}

func (a *App) dataAttachURL(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireAction(w, s, "content.publish") {
		return
	}
	var body struct {
		PublishID string `json:"publishId"`
		URL       string `json:"url"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	ss, ok := a.webAppStore(w)
	if !ok {
		return
	}
	rec, _ := ss.DataGetRecord(r.Context(), s.AccountID, body.PublishID)
	if rec == nil {
		httpx.JSON(w, 200, map[string]any{"ok": false, "error": "记录不存在"})
		return
	}
	if strings.TrimSpace(body.URL) == "" {
		httpx.JSON(w, 200, map[string]any{"ok": false, "error": "请填写发布链接"})
		return
	}
	id, warn := resolvePlatformItemID(body.URL, rec.Platform)
	if id == "" {
		msg := warn
		// resolve 的失败 warning 带「已登记」后缀，attach 场景 TS 用 warning 原文或默认句
		if parsed := parsePublishURL(body.URL); parsed.failMsg != "" {
			msg = parsed.failMsg
		}
		if msg == "" {
			msg = "无法从链接解析出作品 ID，请检查链接是否正确"
		}
		httpx.JSON(w, 200, map[string]any{"ok": false, "error": msg})
		return
	}
	clash, err := ss.DataAttachItemID(r.Context(), s.AccountID, rec.ID, id)
	if err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
		return
	}
	if clash {
		httpx.JSON(w, 200, map[string]any{"ok": false, "error": "该作品链接已登记在另一条记录上，请勿重复登记"})
		return
	}
	resp := map[string]any{"ok": true, "platformItemId": id}
	if warn != "" {
		resp["warning"] = warn
	}
	httpx.JSON(w, 200, resp)
}

// ---------- CSV 导入 ----------

func parseCSVLine(line string) []string {
	var result []string
	var cur strings.Builder
	inQuotes := false
	runes := []rune(line)
	for i := 0; i < len(runes); i++ {
		c := runes[i]
		if c == '"' && !inQuotes {
			inQuotes = true
		} else if c == '"' && inQuotes {
			if i+1 < len(runes) && runes[i+1] == '"' {
				cur.WriteRune('"')
				i++
			} else {
				inQuotes = false
			}
		} else if c == ',' && !inQuotes {
			result = append(result, cur.String())
			cur.Reset()
		} else {
			cur.WriteRune(c)
		}
	}
	result = append(result, cur.String())
	return result
}

func (a *App) dataImport(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireAction(w, s, "content.publish") {
		return
	}
	if s.AccountID == "" {
		httpx.JSON(w, 200, map[string]any{"ok": false, "imported": 0, "skipped": 0, "errors": []string{"未选择账号"}})
		return
	}
	var body struct {
		CSV string `json:"csv"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	var lines []string
	for _, l := range strings.Split(strings.ReplaceAll(body.CSV, "\r\n", "\n"), "\n") {
		if strings.TrimSpace(l) != "" {
			lines = append(lines, l)
		}
	}
	if len(lines) < 2 {
		httpx.JSON(w, 200, map[string]any{"ok": false, "imported": 0, "skipped": 0, "errors": []string{"CSV 至少需要表头 + 1 行数据"}})
		return
	}
	rows := lines[1:]
	if len(rows) > 200 {
		rows = rows[:200]
	}
	ss, ok := a.webAppStore(w)
	if !ok {
		return
	}
	imported, skipped := 0, 0
	var errs []string
	num := func(cols []string, idx int) int {
		if idx >= len(cols) {
			return 0
		}
		raw := strings.TrimSpace(cols[idx])
		if raw == "" {
			return 0
		}
		n, err := strconv.Atoi(raw)
		if err != nil || n < 0 {
			// TS parseInt 对 "12abc" 取 12；Go 这里取整串解析，边角差异已标注（导入为人工文件，影响小）
			if f, ferr := strconv.ParseFloat(raw, 64); ferr == nil && f >= 0 {
				return int(f)
			}
			return 0
		}
		return n
	}
	for i, row := range rows {
		cols := parseCSVLine(row)
		if len(cols) < 2 {
			errs = append(errs, fmt.Sprintf("第 %d 行：列数不足", i+2))
			skipped++
			continue
		}
		platform := strings.ToLower(strings.TrimSpace(cols[0]))
		if _, ok := platformNames[platform]; !ok {
			errs = append(errs, fmt.Sprintf("第 %d 行：平台 \"%s\" 无效", i+2, cols[0]))
			skipped++
			continue
		}
		title := strings.TrimSpace(cols[1])
		if len([]rune(title)) > 200 {
			title = string([]rune(title)[:200])
		}
		if title == "" {
			errs = append(errs, fmt.Sprintf("第 %d 行：标题为空", i+2))
			skipped++
			continue
		}
		var published *time.Time
		if len(cols) > 2 && strings.TrimSpace(cols[2]) != "" {
			if d, err := time.Parse(time.RFC3339, strings.TrimSpace(cols[2])); err == nil {
				published = &d
			} else if d, err := time.Parse("2006-01-02", strings.TrimSpace(cols[2])); err == nil {
				published = &d
			}
		}
		metrics := map[string]any{"views": num(cols, 3), "likes": num(cols, 4), "comments": num(cols, 5), "shares": num(cols, 6), "collects": num(cols, 7)}
		if len(cols) > 8 && strings.TrimSpace(cols[8]) != "" {
			if f, err := strconv.ParseFloat(strings.TrimSpace(cols[8]), 64); err == nil {
				if f > 1 {
					f = math.Min(1, f/100)
				} else if f < 0 {
					f = 0
				}
				metrics["completion"] = f
			}
		}
		if err := ss.DataImportOwnPost(r.Context(), s.AccountID, platform, title, published, metricsJSON(metrics)); err != nil {
			errs = append(errs, fmt.Sprintf("第 %d 行：写入失败", i+2))
			skipped++
			continue
		}
		imported++
	}
	if len(lines)-1 > 200 {
		errs = append(errs, "超出上限：仅导入前 200 行，剩余已忽略")
	}
	if len(errs) > 10 {
		errs = errs[:10]
	}
	if errs == nil {
		errs = []string{}
	}
	httpx.JSON(w, 200, map[string]any{"ok": imported > 0, "imported": imported, "skipped": skipped, "errors": errs})
}

// ---------- CSV 导出 ----------

var beijing = time.FixedZone("Asia/Shanghai", 8*3600)

func beijingDayKey(t time.Time) string {
	return t.In(beijing).Format("2006-01-02")
}
func sourceTierLabel(source *string) string {
	if source == nil || *source == "manual" || *source == "" {
		return "手填"
	}
	if *source == "plugin" {
		return "插件"
	}
	return "官方"
}
func sourceRank(source *string) int {
	if source == nil || *source == "" || *source == "manual" {
		return 1
	}
	if *source == "plugin" {
		return 2
	}
	return 3
}
func logicalDay(published *time.Time, taken time.Time, milestone *string) *int {
	if milestone != nil && *milestone != "" {
		var n int
		if _, err := fmt.Sscanf(*milestone, "D+%d", &n); err == nil {
			return &n
		}
		if *milestone == "T+48h" {
			n = 2
			return &n
		}
		if *milestone == "T+7d" {
			n = 7
			return &n
		}
	}
	if published == nil {
		return nil
	}
	d := int(math.Floor(float64(taken.Sub(*published)) / float64(24*time.Hour)))
	if d < 0 {
		d = 0
	}
	return &d
}

func metricsHasUsable(m map[string]any) bool {
	for k, v := range m {
		if k == "sources" {
			if s, ok := v.(map[string]any); ok && len(s) > 0 {
				return true
			}
			continue
		}
		if _, ok := v.(float64); ok {
			return true
		}
		if _, ok := v.(int); ok {
			return true
		}
		if _, ok := v.(int64); ok {
			return true
		}
	}
	return false
}

func pickAuthoritative(rec store.PublishRec) *store.SnapshotRec {
	var usable []store.SnapshotRec
	for _, s := range rec.Snapshots {
		if metricsHasUsable(parseMetricsJSON(s.Metrics)) {
			usable = append(usable, s)
		}
	}
	if len(usable) == 0 {
		return nil
	}
	best := usable[0]
	bestDay := -1 << 60
	if d := logicalDay(rec.PublishedAt, best.TakenAt, best.Milestone); d != nil {
		bestDay = *d
	} else {
		bestDay = 0
	}
	for _, s := range usable[1:] {
		day := 0
		if d := logicalDay(rec.PublishedAt, s.TakenAt, s.Milestone); d != nil {
			day = *d
		}
		if day > bestDay {
			best, bestDay = s, day
			continue
		}
		if day < bestDay {
			continue
		}
		cmp := sourceRank(s.Source) - sourceRank(best.Source)
		if cmp > 0 || (cmp == 0 && !s.TakenAt.Before(best.TakenAt)) {
			best = s
		}
	}
	return &best
}

var riskyLead = regexp.MustCompile(`^[=+\-@\t\r]`)

func escapeCell(v any) string {
	s := ""
	switch x := v.(type) {
	case string:
		s = x
	case int:
		s = strconv.Itoa(x)
	case int64:
		s = strconv.FormatInt(x, 10)
	case float64:
		if x == math.Trunc(x) {
			s = strconv.FormatInt(int64(x), 10)
		} else {
			s = strconv.FormatFloat(x, 'f', -1, 64)
		}
	case nil:
		s = ""
	default:
		s = fmt.Sprint(x)
	}
	if riskyLead.MatchString(s) {
		s = "'" + s
	}
	if strings.ContainsAny(s, "\",\n\r") {
		s = "\"" + strings.ReplaceAll(s, "\"", "\"\"") + "\""
	}
	return s
}

func buildCSV(headers []string, rows [][]any) string {
	var b strings.Builder
	b.WriteString("\uFEFF")
	lines := [][]string{}
	lines = append(lines, headers)
	for _, row := range rows {
		var cells []string
		for _, c := range row {
			cells = append(cells, escapeCell(c))
		}
		lines = append(lines, cells)
	}
	// headers 也要 escape（TS buildCsv 对表头同样 map escapeCell，但表头无风险字符，结果一致）
	for i, cells := range lines {
		if i > 0 {
			b.WriteString("\r\n")
		}
		escaped := make([]string, len(cells))
		for j, c := range cells {
			if i == 0 {
				escaped[j] = escapeCell(c)
			} else {
				escaped[j] = c
			}
		}
		b.WriteString(strings.Join(escaped, ","))
	}
	return b.String()
}

func metricCells(m map[string]any) []any {
	get := func(k string) any {
		if v, ok := m[k]; ok {
			return v
		}
		if k == "completion" {
			return ""
		}
		return 0
	}
	return []any{get("views"), get("likes"), get("comments"), get("shares"), get("collects"), get("completion")}
}

func (a *App) dataExport(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireAction(w, s, "content.view") {
		return
	}
	if s.AccountID == "" {
		httpx.JSON(w, 200, map[string]any{"ok": false, "error": "未选择账号"})
		return
	}
	var body struct {
		Scope    string `json:"scope"`
		Range    string `json:"range"`
		Platform string `json:"platform"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	if body.Scope != "publish" && body.Scope != "snapshot" {
		body.Scope = "publish"
	}
	rangeKey := "30d"
	if body.Range == "7d" || body.Range == "30d" || body.Range == "all" {
		rangeKey = body.Range
	}
	ss, ok := a.webAppStore(w)
	if !ok {
		return
	}
	records, err := ss.DataListRecords(r.Context(), s.AccountID)
	if err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
		return
	}
	now := time.Now()
	var start *time.Time
	if rangeKey == "7d" {
		t := now.Add(-7 * 24 * time.Hour)
		start = &t
	} else if rangeKey == "30d" {
		t := now.Add(-30 * 24 * time.Hour)
		start = &t
	}
	var scoped []store.PublishRec
	for _, rec := range records {
		if start != nil && (rec.PublishedAt == nil || rec.PublishedAt.Before(*start)) {
			continue
		}
		if body.Platform != "" && body.Platform != "all" && rec.Platform != body.Platform {
			continue
		}
		scoped = append(scoped, rec)
	}
	fmtDate := func(d *time.Time) string {
		if d == nil {
			return "未记录"
		}
		return beijingDayKey(*d)
	}
	var csv string
	if body.Scope == "snapshot" {
		headers := []string{"平台", "标题", "发布日期", "逻辑日", "来源", "里程碑", "播放", "点赞", "评论", "转发", "收藏", "完播率"}
		var rows [][]any
		for _, rec := range scoped {
			snaps := append([]store.SnapshotRec{}, rec.Snapshots...)
			sort.Slice(snaps, func(i, j int) bool { return snaps[i].TakenAt.Before(snaps[j].TakenAt) })
			title := ""
			if rec.Title != nil {
				title = *rec.Title
			}
			for _, snap := range snaps {
				m := parseMetricsJSON(snap.Metrics)
				day := 0
				if d := logicalDay(rec.PublishedAt, snap.TakenAt, snap.Milestone); d != nil {
					day = *d
				}
				milestone := ""
				if snap.Milestone != nil {
					milestone = *snap.Milestone
				}
				row := []any{platformLabel(rec.Platform), title, fmtDate(rec.PublishedAt), fmt.Sprintf("D+%d", day), sourceTierLabel(snap.Source), milestone}
				row = append(row, metricCells(m)...)
				rows = append(rows, row)
			}
		}
		csv = buildCSV(headers, rows)
	} else {
		headers := []string{"平台", "标题", "发布日期", "选题来源", "播放", "点赞", "评论", "转发", "收藏", "完播率", "数据出处"}
		var rows [][]any
		for _, rec := range scoped {
			title := ""
			if rec.Title != nil {
				title = *rec.Title
			}
			picked := pickAuthoritative(rec)
			mj := rec.Metrics
			var src *string
			if picked != nil {
				mj = picked.Metrics
				src = picked.Source
			} else if len(rec.Snapshots) > 0 {
				latest := rec.Snapshots[0]
				for _, sn := range rec.Snapshots {
					if sn.TakenAt.After(latest.TakenAt) {
						latest = sn
					}
				}
				src = latest.Source
			}
			m := parseMetricsJSON(mj)
			from := "自选"
			if rec.FromRecommend {
				from = "AI推荐"
			}
			row := []any{platformLabel(rec.Platform), title, fmtDate(rec.PublishedAt), from}
			row = append(row, metricCells(m)...)
			row = append(row, sourceTierLabel(src))
			rows = append(rows, row)
		}
		csv = buildCSV(headers, rows)
	}
	tag := "全平台"
	if body.Platform != "" && body.Platform != "all" {
		tag = platformLabel(body.Platform)
	}
	scopeLabel := "发布明细"
	if body.Scope == "snapshot" {
		scopeLabel = "逐日快照"
	}
	filename := fmt.Sprintf("烽火台_%s_%s_%s.csv", scopeLabel, tag, rangeKey)
	httpx.JSON(w, 200, map[string]any{"ok": true, "filename": filename, "dataBase64": base64.StdEncoding.EncodeToString([]byte(csv))})
}

var _ = sort.StringSlice{}

