package store

// WorkflowRun 只读面（对位 lib/workflow/run.ts readWorkflowRun：按 workspace 收窄读一条）。

import (
	"context"
	"time"
)

type WorkflowRunRow struct {
	ID, WorkspaceID, Status string
	AccountID, TemplateID   string
	DraftID                 *string
	StepIndex               int
	Log                     string
	Error                   *string
	UpdatedAt               time.Time
}

type WorkflowRunReadStore interface {
	WorkflowRunByID(ctx context.Context, workspaceID, id string) (*WorkflowRunRow, error)
}
