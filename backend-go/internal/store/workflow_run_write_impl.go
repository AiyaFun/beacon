package store

import (
	"context"
	"time"
)

func (p *Postgres) CreateWorkflowRun(ctx context.Context, run WorkflowRunRow) error {
	if run.ID == "" {
		run.ID = agentStepID()
	}
	_, err := p.Pool.Exec(ctx, `INSERT INTO "WorkflowRun" (id,"workspaceId","accountId","templateId","draftId",status,"stepIndex",log,error) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`,
		run.ID, run.WorkspaceID, run.AccountID, run.TemplateID, run.DraftID, run.Status, run.StepIndex, run.Log, run.Error)
	return err
}

func (p *Postgres) UpdateWorkflowRun(ctx context.Context, run WorkflowRunRow) error {
	_, err := p.Pool.Exec(ctx, `UPDATE "WorkflowRun" SET status=$3,"stepIndex"=$4,log=$5,error=$6,"draftId"=$7 WHERE id=$1 AND "workspaceId"=$2`,
		run.ID, run.WorkspaceID, run.Status, run.StepIndex, run.Log, run.Error, run.DraftID)
	return err
}

func (m *Memory) CreateWorkflowRun(_ context.Context, run WorkflowRunRow) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.WorkflowRuns == nil {
		m.WorkflowRuns = map[string]WorkflowRunRow{}
	}
	if run.ID == "" {
		run.ID = newCUIDish()
	}
	run.UpdatedAt = time.Now()
	m.WorkflowRuns[run.ID] = run
	return nil
}

func (m *Memory) UpdateWorkflowRun(_ context.Context, run WorkflowRunRow) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.WorkflowRuns == nil {
		m.WorkflowRuns = map[string]WorkflowRunRow{}
	}
	run.UpdatedAt = time.Now()
	m.WorkflowRuns[run.ID] = run
	return nil
}
