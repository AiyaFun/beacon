package api

import (
	"encoding/json"
	"net/http"
	"regexp"
	"sort"
	"strings"

	"iyunci.cn/beacon/internal/httpx"
	"iyunci.cn/beacon/internal/store"
)

// ── 读者提问与原声（轮14-①）：对位 reader-questions.ts + reader-voice.ts ──
// 提问：InspirationItem source='comment'，askedBreak 按 `${platform}:${workKey}` 归作品，
// 'unknown' 与 'sha:' 跳过逐作品归属（不张冠李戴）；原声：ReaderComment scope='own'
// 近 500 条统计（分类占比 + n-gram 关心话题 DF≥2、子串被长词吃掉则丢），
// 只回给人读的字段，不回 author 等身份字段（与 TS select 同清单）。

var commentKinds = []string{"question", "demand", "praise", "complaint", "other"}
var commentKindLabels = map[string]string{"question": "在问", "demand": "想要", "praise": "认可", "complaint": "不满", "other": "其它"}

func groupQuestionsByWork(items []store.QuestionItem) map[string][]map[string]any {
	byWork := map[string][]map[string]any{}
	for _, it := range items {
		if it.Platform == nil || *it.Platform == "" {
			continue
		}
		brk := map[string]float64{}
		_ = json.Unmarshal([]byte(it.AskedBreak), &brk)
		for workKey, count := range brk {
			if workKey == "unknown" || strings.HasPrefix(workKey, "sha:") || count <= 0 {
				continue
			}
			key := *it.Platform + ":" + workKey
			byWork[key] = append(byWork[key], map[string]any{"text": it.Title, "count": int(count)})
		}
	}
	for _, list := range byWork {
		sort.Slice(list, func(i, j int) bool { return list[i]["count"].(int) > list[j]["count"].(int) })
	}
	return byWork
}

var clauseSplitRe = regexp.MustCompile(`[\s、,，。.!！?？;；:：~～…()（）"'\[\]【】\-—/|]+`)

const stopChars = "的了是我你他她它们在有和就不人都一个上也很到说要去会着没看好自这那么什呢吗吧啊把被让给对从但还能可以真太更最之其与及为以于呀哦嗯啦嘛哈呵噢欸诶哇喔咦哟嘿啥咋咯嘞喽呗么样种些点儿地得着过来下啊哎唉呃额呐嗯哦噶嘎"

var stopCharSet = func() map[rune]bool {
	m := map[rune]bool{}
	for _, r := range stopChars {
		m[r] = true
	}
	return m
}()

func isStopGram(g string) bool {
	rs := []rune(g)
	if len(rs) <= 2 {
		for _, r := range rs {
			if stopCharSet[r] {
				return true
			}
		}
		return false
	}
	for _, r := range rs {
		if !stopCharSet[r] {
			return false
		}
	}
	return true
}

type concernTopic struct {
	Term    string   `json:"term"`
	Docs    int      `json:"docs"`
	Samples []string `json:"samples"`
}

func extractConcerns(texts []string, limit int) []concernTopic {
	df := map[string]map[int]bool{}
	for i, text := range texts {
		for _, clause := range clauseSplitRe.Split(text, -1) {
			rs := []rune(strings.TrimSpace(clause))
			if len(rs) < 2 {
				continue
			}
			for n := 2; n <= 4; n++ {
				for s := 0; s+n <= len(rs); s++ {
					g := string(rs[s : s+n])
					if isStopGram(g) {
						continue
					}
					if df[g] == nil {
						df[g] = map[int]bool{}
					}
					df[g][i] = true
				}
			}
		}
	}
	type cand struct {
		term string
		docs int
		idx  map[int]bool
	}
	var counted []cand
	for term, idx := range df {
		if len(idx) >= 2 {
			counted = append(counted, cand{term, len(idx), idx})
		}
	}
	sort.Slice(counted, func(i, j int) bool {
		if len([]rune(counted[i].term)) != len([]rune(counted[j].term)) {
			return len([]rune(counted[i].term)) > len([]rune(counted[j].term))
		}
		return counted[i].docs > counted[j].docs
	})
	var kept []cand
	for _, t := range counted {
		absorbed := false
		for _, k := range kept {
			if strings.Contains(k.term, t.term) && k.docs >= t.docs {
				absorbed = true
				break
			}
		}
		if !absorbed {
			kept = append(kept, t)
		}
	}
	sort.Slice(kept, func(i, j int) bool {
		if kept[i].docs != kept[j].docs {
			return kept[i].docs > kept[j].docs
		}
		return len([]rune(kept[i].term)) > len([]rune(kept[j].term))
	})
	out := []concernTopic{}
	for _, t := range kept {
		if len(out) >= limit {
			break
		}
		idxs := []int{}
		for i := range t.idx {
			idxs = append(idxs, i)
		}
		sort.Ints(idxs)
		samples := []string{}
		for _, i := range idxs {
			if len(samples) >= 3 {
				break
			}
			samples = append(samples, texts[i])
		}
		out = append(out, concernTopic{Term: t.term, Docs: t.docs, Samples: samples})
	}
	return out
}

func (a *App) dataReadersStore(w http.ResponseWriter) (store.DataReadersStore, bool) {
	ds, ok := a.Store.(store.DataReadersStore)
	if !ok {
		notMigrated(w, "data readers store")
		return nil, false
	}
	return ds, true
}

func (a *App) dataReaders(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireAction(w, s, "content.view") {
		return
	}
	ds, ok := a.dataReadersStore(w)
	if !ok {
		return
	}
	ctx := r.Context()
	items, err := ds.ReaderQuestionItems(ctx, s.WorkspaceID, s.AccountID)
	if err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
		return
	}
	comments, err := ds.ReaderCommentsOwn(ctx, s.WorkspaceID, s.AccountID, 500)
	if err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
		return
	}
	// 分类占比（启发式粗分类，SPA 须标「大致分类」）
	counts := map[string]int{}
	for _, c := range comments {
		k := c.Kind
		found := false
		for _, kk := range commentKinds {
			if kk == k {
				found = true
			}
		}
		if !found {
			k = "other"
		}
		counts[k]++
	}
	kinds := []map[string]any{}
	total := len(comments)
	for _, k := range commentKinds {
		if counts[k] > 0 {
			pct := 0.0
			if total > 0 {
				pct = float64(counts[k]) / float64(total)
			}
			kinds = append(kinds, map[string]any{"kind": k, "label": commentKindLabels[k], "count": counts[k], "pct": pct})
		}
	}
	sort.Slice(kinds, func(i, j int) bool { return kinds[i]["count"].(int) > kinds[j]["count"].(int) })
	texts := []string{}
	for _, c := range comments {
		texts = append(texts, c.Text)
	}
	recent := []map[string]any{}
	for i, c := range comments {
		if i >= 50 {
			break
		}
		recent = append(recent, map[string]any{"id": c.ID, "text": c.Text, "kind": c.Kind, "platform": c.Platform,
			"workKey": c.WorkKey, "workTitle": c.WorkTitle, "collectedAt": c.CollectedAt})
	}
	// 逐作品原声分组计数（与提问同一 key 口径，unknown/sha 跳过）
	byWorkCount := map[string]int{}
	for _, c := range comments {
		if c.WorkKey == "unknown" || strings.HasPrefix(c.WorkKey, "sha:") {
			continue
		}
		byWorkCount[c.Platform+":"+c.WorkKey]++
	}
	httpx.JSON(w, 200, map[string]any{"ok": true,
		"questionsByWork": groupQuestionsByWork(items),
		"voice":           map[string]any{"total": total, "kinds": kinds, "concerns": extractConcerns(texts, 12), "recent": recent, "byWorkCount": byWorkCount},
		"note":            "分类为启发式粗分（大致分类，不是满意度结论）；无评论渠道时为空态，不充数"})
}
