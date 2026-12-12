package store

import "context"

// WorkflowRunWriteStore 运行写面（建行/回写状态与日志）。
type WorkflowRunWriteStore interface {
	CreateWorkflowRun(ctx context.Context, run WorkflowRunRow) error
	UpdateWorkflowRun(ctx context.Context, run WorkflowRunRow) error
}
