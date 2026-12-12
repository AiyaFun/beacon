package store

// 记忆向量存储（轮21）：与 TS lib/vector/store.ts 同表同口径——MemoryEntry.embedding 存 JSON
// float[]、embedding_vec 存 pgvector（生产 HNSW），不新造第二份存储。未配 BEACON_EMBED_* 时
// 调用方不写不查，行为与此前一致。

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"

	"iyunci.cn/beacon/internal/embed"
)

// SemanticMemoryHit 语义召回命中（Score=余弦相似，PG 侧由 1-dist 换算）。
type SemanticMemoryHit struct {
	Row   PersonaMemoryRow
	Score float64
}

// MemoryVectorStore 向量补算/语义检索面（PG+Memory 双实现）。
type MemoryVectorStore interface {
	// MemoryEmbeddingTargets 缺向量的生效记忆（补算目标，时间倒序，上限 limit）。
	MemoryEmbeddingTargets(ctx context.Context, workspaceID string, limit int) ([]JobMemory, error)
	// SetMemoryEmbedding 同写 JSON 列与 pgvector 列。
	SetMemoryEmbedding(ctx context.Context, id string, vec []float64) error
	// MemorySemanticSearch 按余弦最近邻取 k 条（本账号 + 工作区共享、active、有向量）。
	MemorySemanticSearch(ctx context.Context, workspaceID, accountID string, queryVec []float64, k int) ([]SemanticMemoryHit, error)
}

func vecLiteral(vec []float64) string {
	parts := make([]string, len(vec))
	for i, x := range vec {
		parts[i] = strconv.FormatFloat(x, 'g', -1, 64)
	}
	return "[" + strings.Join(parts, ",") + "]"
}

func (p *Postgres) MemoryEmbeddingTargets(ctx context.Context, workspaceID string, limit int) ([]JobMemory, error) {
	rows, err := p.Pool.Query(ctx, `SELECT id,content FROM "MemoryEntry" WHERE "workspaceId"=$1 AND active=true AND embedding_vec IS NULL ORDER BY "updatedAt" DESC LIMIT $2`, workspaceID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []JobMemory
	for rows.Next() {
		var m JobMemory
		if err := rows.Scan(&m.ID, &m.Content); err != nil {
			return nil, err
		}
		m.WorkspaceID = workspaceID
		out = append(out, m)
	}
	return out, rows.Err()
}

func (p *Postgres) SetMemoryEmbedding(ctx context.Context, id string, vec []float64) error {
	raw, _ := json.Marshal(vec)
	_, err := p.Pool.Exec(ctx, `UPDATE "MemoryEntry" SET embedding=$2, embedding_vec=$3::vector WHERE id=$1`, id, string(raw), vecLiteral(vec))
	return err
}

func (p *Postgres) MemorySemanticSearch(ctx context.Context, workspaceID, accountID string, queryVec []float64, k int) ([]SemanticMemoryHit, error) {
	rows, err := p.Pool.Query(ctx, `SELECT id,"workspaceId",type,content,"accountId",confidence,"hitCount",active,"createdAt","updatedAt",(embedding_vec <=> $1::vector) AS dist FROM "MemoryEntry" WHERE "workspaceId"=$2 AND active=true AND embedding_vec IS NOT NULL AND ("accountId"=$4 OR "accountId" IS NULL) ORDER BY dist ASC LIMIT $3`,
		vecLiteral(queryVec), workspaceID, k, accountID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []SemanticMemoryHit
	for rows.Next() {
		var h SemanticMemoryHit
		var dist float64
		if err := rows.Scan(&h.Row.ID, &h.Row.WorkspaceID, &h.Row.Type, &h.Row.Content, &h.Row.AccountID, &h.Row.Confidence, &h.Row.HitCount, &h.Row.Active, &h.Row.CreatedAt, &h.Row.UpdatedAt, &dist); err != nil {
			return nil, err
		}
		h.Score = 1 - dist
		out = append(out, h)
	}
	return out, rows.Err()
}

func (m *Memory) MemoryEmbeddingTargets(_ context.Context, workspaceID string, limit int) ([]JobMemory, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []JobMemory
	for _, e := range m.Memories {
		if e.WorkspaceID == workspaceID && e.Active && e.Embedding == "" {
			out = append(out, JobMemory{ID: e.ID, WorkspaceID: e.WorkspaceID, Type: e.Type, Content: e.Content, AccountID: e.AccountID, Confidence: e.Confidence, HitCount: e.HitCount, Active: e.Active})
		}
		if len(out) >= limit {
			break
		}
	}
	return out, nil
}

func (m *Memory) SetMemoryEmbedding(_ context.Context, id string, vec []float64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	raw, _ := json.Marshal(vec)
	for i, e := range m.Memories {
		if e.ID == id {
			m.Memories[i].Embedding = string(raw)
		}
	}
	return nil
}

func (m *Memory) MemorySemanticSearch(_ context.Context, workspaceID, accountID string, queryVec []float64, k int) ([]SemanticMemoryHit, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []SemanticMemoryHit
	for _, e := range m.Memories {
		if e.WorkspaceID != workspaceID || !e.Active || e.Embedding == "" {
			continue
		}
		if e.AccountID != nil && *e.AccountID != accountID {
			continue
		}
		var vec []float64
		if json.Unmarshal([]byte(e.Embedding), &vec) != nil || len(vec) == 0 {
			continue
		}
		score := embed.Cosine(queryVec, vec)
		if score <= 0 {
			continue
		}
		out = append(out, SemanticMemoryHit{
			Row:   PersonaMemoryRow{ID: e.ID, WorkspaceID: e.WorkspaceID, Type: e.Type, Content: e.Content, AccountID: e.AccountID, Confidence: e.Confidence, HitCount: e.HitCount, Active: e.Active},
			Score: score,
		})
	}
	for i := 0; i < len(out); i++ {
		for j := i + 1; j < len(out); j++ {
			if out[j].Score > out[i].Score {
				out[i], out[j] = out[j], out[i]
			}
		}
	}
	if len(out) > k {
		out = out[:k]
	}
	return out, nil
}

var _ MemoryVectorStore = (*Postgres)(nil)
var _ MemoryVectorStore = (*Memory)(nil)
