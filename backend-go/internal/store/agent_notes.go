package store

// AgentRunNote 追问面（对位 AgentRunNote 表）：还没被模型读到的标未送达。

import (
	"context"
	"time"
)

type RunNoteRow struct {
	ID         string
	RunID      string
	Text       string
	ConsumedAt *time.Time
	CreatedAt  time.Time
}

type AgentNoteStore interface {
	AppendRunNote(ctx context.Context, runID, text string) error
	// DrainRunNotes 取未消费追问并标已消费（执行器在轮次开头/停步前排干）。
	DrainRunNotes(ctx context.Context, runID string) ([]RunNoteRow, error)
	// RecentRunNotes 最近追问原文（教训回路用，新到旧）。
	RecentRunNotes(ctx context.Context, runIDs []string, limit int) ([]RunNoteRow, error)
}
