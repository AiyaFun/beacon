package api

import (
	"encoding/json"
	"net/http"

	"iyunci.cn/beacon/internal/httpx"
)

// ── 受众画像（轮14-④）：对位 lib/ingest/own-account.ts readAudience + AudienceCard ──
// AudienceProfile(accountId, platform) 一行：gender/age/region/interest 四桶 JSON 原样回，
// 每桶附占比最高的 3 项（topBuckets：降序、过滤 0）；无行 → audience=null 空态如实，
// 不拿粉丝数冒充画像。平台取 ?platform=，与粉丝曲线同一指定口径。

func topBuckets(raw string, n int) []map[string]any {
	m := map[string]float64{}
	_ = json.Unmarshal([]byte(raw), &m)
	type kv struct {
		name  string
		share float64
	}
	var list []kv
	for k, v := range m {
		if v > 0 {
			list = append(list, kv{k, v})
		}
	}
	for i := 0; i < len(list); i++ {
		for j := i + 1; j < len(list); j++ {
			if list[j].share > list[i].share {
				list[i], list[j] = list[j], list[i]
			}
		}
	}
	out := []map[string]any{}
	for i, e := range list {
		if i >= n {
			break
		}
		out = append(out, map[string]any{"name": e.name, "share": e.share})
	}
	return out
}

func (a *App) dataAudience(w http.ResponseWriter, r *http.Request, _ map[string]string) {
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
	platform := r.URL.Query().Get("platform")
	if platform == "" {
		// 未指定默认 douyin（SPA 按当前筛选传参；默认口径在响应 note 里说明）
		platform = "douyin"
	}
	g, ag, rg, in, upd, found, err := ds.AudienceProfileRaw(r.Context(), s.AccountID, platform)
	if err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
		return
	}
	if !found {
		httpx.JSON(w, 200, map[string]any{"ok": true, "platform": platform, "audience": nil,
			"note": "暂无账号级受众数据：用插件在创作者后台回填粉丝与画像后生成（空态如实，不拿粉丝数冒充画像）"})
		return
	}
	parse := func(raw string) any {
		var m map[string]float64
		_ = json.Unmarshal([]byte(raw), &m)
		if m == nil {
			m = map[string]float64{}
		}
		return m
	}
	httpx.JSON(w, 200, map[string]any{"ok": true, "platform": platform, "audience": map[string]any{
		"gender": parse(g), "age": parse(ag), "region": parse(rg), "interest": parse(in), "updatedAt": upd,
		"top": map[string]any{"gender": topBuckets(g, 3), "age": topBuckets(ag, 3), "region": topBuckets(rg, 3), "interest": topBuckets(in, 3)},
	}})
}
