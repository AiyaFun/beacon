package api

// 记忆向量补算（轮21-C）：对位 TS backfillMissingEmbeddings（optimize_memory 每日自愈路径）。
// 只在配了远端 embedder 时跑；未配恒回 0 且调用方如实注记。单批失败不红整条任务（下轮再补）。

import (
	"context"

	"iyunci.cn/beacon/internal/embed"
	"iyunci.cn/beacon/internal/store"
)

// backfillMemoryEmbeddings 给某工作区缺向量的生效记忆补算（上限 limit），返回补成条数与通道名。
func (a *App) backfillMemoryEmbeddings(ctx context.Context, workspaceID string, limit int) (int, string) {
	e := embed.FromEnv()
	if e.Mocked() {
		return 0, ""
	}
	vs, ok := a.Store.(store.MemoryVectorStore)
	if !ok {
		return 0, ""
	}
	targets, err := vs.MemoryEmbeddingTargets(ctx, workspaceID, limit)
	if err != nil || len(targets) == 0 {
		return 0, e.Name()
	}
	texts := make([]string, len(targets))
	for i, t := range targets {
		texts[i] = t.Content
	}
	vecs, err := e.Embed(ctx, texts)
	if err != nil || len(vecs) != len(targets) {
		return 0, e.Name()
	}
	done := 0
	for i, t := range targets {
		if vs.SetMemoryEmbedding(ctx, t.ID, vecs[i]) == nil {
			done++
		}
	}
	return done, e.Name()
}

// embedMemoryByID 给指定记忆行补向量（写时补算）：远端未配/失败一律静默，绝不挡主流程。
func (a *App) embedMemoryByID(ctx context.Context, id, content string) {
	e := embed.FromEnv()
	if e.Mocked() || id == "" {
		return
	}
	vs, ok := a.Store.(store.MemoryVectorStore)
	if !ok {
		return
	}
	vecs, err := e.Embed(ctx, []string{content})
	if err != nil || len(vecs) != 1 {
		return
	}
	_ = vs.SetMemoryEmbedding(ctx, id, vecs[0])
}

// writeMemoryWithEmbed 对位 TS writeMemory→upsertMemoryEmbedding（.catch 静默）：
// 先按既有口径写记忆（去重累加），再定位刚写的那条缺向量行补算；与每日补算同表同法、
// 行级幂等（已有向量不重写），不重复造数据。主流程写失败时不补、补失败时不回滚主流程。
func (a *App) writeMemoryWithEmbed(ctx context.Context, workspaceID, accountID, typ, content string, confidence float64) {
	ss, ok := a.Store.(store.WebAppStore)
	if !ok {
		return
	}
	if err := ss.WritePreferenceMemory(ctx, workspaceID, accountID, typ, content, confidence); err != nil {
		return
	}
	e := embed.FromEnv()
	if e.Mocked() {
		return
	}
	vs, ok := a.Store.(store.MemoryVectorStore)
	if !ok {
		return
	}
	targets, err := vs.MemoryEmbeddingTargets(ctx, workspaceID, 200)
	if err != nil {
		return
	}
	for _, t := range targets {
		if t.Type == typ && t.Content == content {
			a.embedMemoryByID(ctx, t.ID, content)
			return
		}
	}
}
