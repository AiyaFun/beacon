package api

// 粗排语义匹配 semanticPersonaFit（轮22-1）：对位 lib/topic/semantic.ts + scoring.ts coarseRank 的 fit 因子。
// 三约束逐字守：①mocked（未配远端 embedder）不启用回空表；②远端失败回空表不阻塞生成；
// ③fit = max(词形分, 语义分) 只加不减，词形永远是地板，负余弦按 0 不拉伸。
// Go 生成管线无 TS 完整 coarseRank（heat/饱和/时效因子未迁），本轮只接 fit 本体：对喂给 LLM 的
// 热榜候选池按 fit 降序（语义表为空时原序一字不变），不新造其余因子。

import (
	"context"
	"sort"
	"strings"

	"iyunci.cn/beacon/internal/embed"
)

// personaSemanticText 对位 personaText：niche；identity；valueProp；canDo 以「；」连接。
func personaSemanticText(card personaCard) string {
	var parts []string
	for _, v := range []string{card.Niche, card.Identity, card.ValueProp} {
		if strings.TrimSpace(v) != "" {
			parts = append(parts, v)
		}
	}
	parts = append(parts, card.CanDo...)
	return strings.Join(parts, "；")
}

// semanticPersonaFit 标题→语义 fit（0-1）；未配/失败/无人设文本一律回空表（约束 1、2）。
func (a *App) semanticPersonaFit(ctx context.Context, titles []string, card personaCard) map[string]float64 {
	e := embed.FromEnv()
	if e.Mocked() {
		return map[string]float64{}
	}
	text := personaSemanticText(card)
	if text == "" || len(titles) == 0 {
		return map[string]float64{}
	}
	seen := map[string]bool{}
	var unique []string
	for _, t := range titles {
		if !seen[t] {
			seen[t] = true
			unique = append(unique, t)
		}
		if len(unique) >= 60 {
			break
		}
	}
	vecs, err := e.Embed(ctx, append([]string{text}, unique...))
	if err != nil || len(vecs) != len(unique)+1 {
		return map[string]float64{}
	}
	out := map[string]float64{}
	for i, t := range unique {
		c := embed.Cosine(vecs[0], vecs[i+1])
		if c < 0 {
			c = 0
		}
		out[t] = c
	}
	return out
}

// personaShinglesSet 对位 personaShingles：赛道文本拼接后取 2-gram 集。
func personaShinglesSet(card personaCard) map[string]bool {
	var parts []string
	for _, v := range []string{card.Niche, card.Identity, card.ValueProp} {
		if v != "" {
			parts = append(parts, v)
		}
	}
	parts = append(parts, card.CanDo...)
	return textShingles(strings.Join(parts, ""))
}

// titleMatchScoreGo 对位 titleMatchScore：标题包含的人设 2-gram 数 /3 封顶 1。
func titleMatchScoreGo(title string, shingles map[string]bool) float64 {
	t := strings.ToLower(title)
	match := 0
	for sh := range shingles {
		if strings.Contains(t, sh) {
			match++
		}
	}
	f := float64(match) / 3
	if f > 1 {
		f = 1
	}
	return f
}

// orderHotByPersonaFit 热榜候选按 fit=max(词形,语义) 降序返回下标序；语义表为空时回原序（未配回归不变）。
func (a *App) orderHotByPersonaFit(ctx context.Context, titles []string, card personaCard) []int {
	order := make([]int, len(titles))
	for i := range titles {
		order[i] = i
	}
	semantic := a.semanticPersonaFit(ctx, titles, card)
	if len(semantic) == 0 {
		return order
	}
	shingles := personaShinglesSet(card)
	fit := make([]float64, len(titles))
	for i, t := range titles {
		f := titleMatchScoreGo(t, shingles)
		if sv, ok := semantic[t]; ok && sv > f {
			f = sv
		}
		fit[i] = f
	}
	sort.SliceStable(order, func(x, y int) bool { return fit[order[x]] > fit[order[y]] })
	return order
}
