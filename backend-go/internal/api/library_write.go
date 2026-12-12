package api

// library 写面（轮15 组2）：对位 app/(app)/inspiration/actions.ts 四动作
// （手动加条 / 粘贴评论挖提问 / 归档 / 恢复 / 删除），topic.manage + demoGuard。
// 挖提问判定逐字对位 lib/topic/sources/questions.ts（保守判定、2-gram 归并、代表句取最短）。
// 剪藏链接直抓在 clip.go（轮17 A1）；插件回传 clipCaptured 与粘贴正文 clipText 仍走机器人/插件通道。

import (
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"strings"

	"iyunci.cn/beacon/internal/httpx"
	"iyunci.cn/beacon/internal/store"
)

func trimPtr(s string) *string {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	return &s
}

func (a *App) libraryGuard(w http.ResponseWriter, r *http.Request) (*store.Session, store.MediaPagesStore, store.ExtensionStore, bool) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return nil, nil, nil, false
	}
	if !a.requireAction(w, s, "topic.manage") {
		return nil, nil, nil, false
	}
	if !demoGuard(w, s) {
		return nil, nil, nil, false
	}
	ms, ok := a.mediaPagesStore(w)
	if !ok {
		return nil, nil, nil, false
	}
	es, ok := a.Store.(store.ExtensionStore)
	if !ok {
		notMigrated(w, "extension store")
		return nil, nil, nil, false
	}
	return s, ms, es, true
}

func (a *App) libraryAdd(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, _, es, ok := a.libraryGuard(w, r)
	if !ok {
		return
	}
	var body struct {
		Title  string `json:"title"`
		Note   string `json:"note"`
		URL    string `json:"url"`
		Author string `json:"author"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	title := strings.TrimSpace(body.Title)
	if title == "" || len([]rune(title)) > 200 {
		httpx.JSON(w, 400, map[string]any{"ok": false, "error": "标题不能为空且不超过 200 字"})
		return
	}
	note := strings.TrimSpace(body.Note)
	if len([]rune(note)) > 300 {
		httpx.JSON(w, 400, map[string]any{"ok": false, "error": "备注不超过 300 字"})
		return
	}
	urlv := strings.TrimSpace(body.URL)
	if urlv != "" && (len(urlv) > 500 || (!strings.HasPrefix(urlv, "http://") && !strings.HasPrefix(urlv, "https://"))) {
		httpx.JSON(w, 400, map[string]any{"ok": false, "error": "链接不合法"})
		return
	}
	author := strings.TrimSpace(body.Author)
	if len([]rune(author)) > 100 {
		httpx.JSON(w, 400, map[string]any{"ok": false, "error": "作者不超过 100 字"})
		return
	}
	id, dup, _, err := es.IngestInspiration(r.Context(), s.WorkspaceID, store.Inspiration{
		WorkspaceID: s.WorkspaceID, AccountID: &s.AccountID, Title: title,
		Note: trimPtr(note), URL: trimPtr(urlv), Author: trimPtr(author), Source: "manual",
	})
	if err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
		return
	}
	httpx.JSON(w, 200, map[string]any{"ok": true, "id": id, "duplicate": dup})
}

var noisePrefixRe = regexp.MustCompile(`^[\s\d\.、)）:：]*(?:回复\s*[^\s:：]+\s*[:：]?\s*|@[^\s]+\s*)?`)

func normalizeQuestionLine(line string) string {
	return strings.TrimSpace(noisePrefixRe.ReplaceAllString(line, ""))
}

var questionStrong = []string{"为什么", "为啥", "怎么办", "怎么弄", "怎么做", "如何", "是不是", "能不能", "可不可以", "有没有", "要不要", "值不值", "值得吗", "哪个好", "哪家好", "求推荐", "求教程", "求分享", "请问", "想问", "想知道", "有推荐吗", "多久", "多少钱", "贵不贵", "难不难", "靠谱吗"}
var questionWeak = []string{"怎么", "哪个", "哪些", "什么时候", "在哪"}
var questionDemand = []string{"求一期", "求一个", "求个", "求更新", "求出", "催更", "蹲一个", "蹲一期", "蹲个", "什么时候出", "什么时候更新", "啥时候出", "啥时候更新", "能出个", "能出一期", "能不能出", "可以出个", "出一期", "想看你", "想看看", "还想看", "想看更多"}

func containsAny(s string, words []string) bool {
	for _, w := range words {
		if strings.Contains(s, w) {
			return true
		}
	}
	return false
}

// isQuestionLine 对位 isQuestion：长度 5–60 rune、诉求>强标记>句末吗/呢>弱标记+问号。
func isQuestionLine(line string) bool {
	t := normalizeQuestionLine(line)
	n := len([]rune(t))
	if n < 5 || n > 60 {
		return false
	}
	if containsAny(t, questionDemand) {
		return true
	}
	if containsAny(t, questionStrong) {
		return true
	}
	trimmed := strings.TrimRight(t, " \t?？!！。,，~～、.")
	if strings.HasSuffix(trimmed, "吗") || strings.HasSuffix(trimmed, "呢") {
		return true
	}
	if !strings.ContainsAny(t, "?？") {
		return false
	}
	return containsAny(t, questionWeak)
}

type extractedQuestion struct {
	Text     string
	Count    int
	Variants []string
}

// extractQuestions 对位 extractQuestions：同组共享 ≥2 个 2-gram，代表句取最短，按次数降序取前 limit。
func extractQuestions(raw string, limit int) []extractedQuestion {
	type group struct {
		rep     string
		grams   map[string]bool
		members []string
	}
	var groups []*group
	for _, line := range strings.FieldsFunc(raw, func(r rune) bool { return r == '\n' || r == '\r' }) {
		line = normalizeQuestionLine(line)
		if line == "" || !isQuestionLine(line) {
			continue
		}
		grams := textShingles(line)
		var hit *group
		for _, g := range groups {
			overlap := 0
			for x := range grams {
				if g.grams[x] {
					overlap++
					if overlap >= 2 {
						break
					}
				}
			}
			if overlap >= 2 {
				hit = g
				break
			}
		}
		if hit != nil {
			hit.members = append(hit.members, line)
			if len([]rune(line)) < len([]rune(hit.rep)) {
				hit.rep = line
			}
		} else {
			groups = append(groups, &group{rep: line, grams: grams, members: []string{line}})
		}
	}
	out := []extractedQuestion{}
	for _, g := range groups {
		seen := map[string]bool{}
		var variants []string
		for _, m := range g.members {
			if m != g.rep && !seen[m] {
				seen[m] = true
				variants = append(variants, m)
			}
		}
		if len(variants) > 3 {
			variants = variants[:3]
		}
		out = append(out, extractedQuestion{Text: g.rep, Count: len(g.members), Variants: variants})
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return len([]rune(out[i].Text)) < len([]rune(out[j].Text))
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out
}

func (a *App) libraryMineQuestions(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, _, es, ok := a.libraryGuard(w, r)
	if !ok {
		return
	}
	var body struct {
		Raw   string `json:"raw"`
		Scope string `json:"scope"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	text := strings.TrimSpace(body.Raw)
	if len([]rune(text)) < 10 {
		httpx.JSON(w, 400, map[string]any{"ok": false, "error": "内容太短，请把评论区的文字整段粘进来"})
		return
	}
	if len([]rune(text)) > 40000 {
		httpx.JSON(w, 400, map[string]any{"ok": false, "error": "一次最多 4 万字，请分批粘贴"})
		return
	}
	questions := extractQuestions(text, 20)
	if len(questions) == 0 {
		httpx.JSON(w, 400, map[string]any{"ok": false, "error": "没挖到提问句。判定刻意从严——宁可漏掉几条，也不把陈述句当成问题灌进选题池。"})
		return
	}
	source := "comment"
	if body.Scope == "rival" {
		source = "rival-comment"
	}
	created := 0
	for _, q := range questions {
		asked := "读者提问"
		if q.Count > 1 {
			asked = "被问到多次"
			asked = "被问到 " + fmt.Sprintf("%d", q.Count) + " 次"
		}
		note := asked
		if len(q.Variants) > 0 {
			note += "；其它问法：" + strings.Join(q.Variants, " / ")
		}
		_, dup, _, err := es.IngestInspiration(r.Context(), s.WorkspaceID, store.Inspiration{
			WorkspaceID: s.WorkspaceID, AccountID: &s.AccountID, Title: q.Text, Note: &note, Source: source,
		})
		if err == nil && !dup {
			created++
		}
	}
	httpx.JSON(w, 200, map[string]any{"ok": true, "created": created, "found": len(questions)})
}

func (a *App) librarySetState(state string, clearUsed bool) httpx.Handler {
	return func(w http.ResponseWriter, r *http.Request, _ map[string]string) {
		s, ms, _, ok := a.libraryGuard(w, r)
		if !ok {
			return
		}
		var body struct {
			ID string `json:"id"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		done, err := ms.InspirationSetState(r.Context(), s.WorkspaceID, body.ID, state, clearUsed)
		if err != nil {
			httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
			return
		}
		if !done {
			httpx.JSON(w, 404, map[string]any{"ok": false, "error": "条目不存在"})
			return
		}
		httpx.JSON(w, 200, map[string]any{"ok": true})
	}
}

func (a *App) libraryDelete(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ms, _, ok := a.libraryGuard(w, r)
	if !ok {
		return
	}
	var body struct {
		ID string `json:"id"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	done, err := ms.InspirationDelete(r.Context(), s.WorkspaceID, body.ID)
	if err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
		return
	}
	if !done {
		httpx.JSON(w, 404, map[string]any{"ok": false, "error": "条目不存在"})
		return
	}
	httpx.JSON(w, 200, map[string]any{"ok": true})
}
