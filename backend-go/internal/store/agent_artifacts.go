package store

import (
	"context"
	"time"
)

// AgentArtifactRow 产物一行（松引用不加外键，与 Prisma AgentArtifact 一致）。
type AgentArtifactRow struct {
	ID        string
	RunID     string
	Kind      string
	RefID     string
	Label     string
	CreatedAt time.Time
}

// AgentArtifactStore 产物登记/清单面（PG/内存双实现）。
type AgentArtifactStore interface {
	CreateAgentArtifacts(ctx context.Context, rows []AgentArtifactRow) error
	ListAgentArtifacts(ctx context.Context, runID string) ([]AgentArtifactRow, error)
}
