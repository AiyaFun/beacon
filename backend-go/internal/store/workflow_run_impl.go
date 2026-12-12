package store

import "context"

func (p *Postgres) WorkflowRunByID(ctx context.Context, workspaceID, id string) (*WorkflowRunRow, error) {
	var r WorkflowRunRow
	err := p.Pool.QueryRow(ctx, `SELECT id,"workspaceId",status,"draftId","stepIndex",log,error,"updatedAt" FROM "WorkflowRun" WHERE id=$1 AND "workspaceId"=$2`, id, workspaceID).
		Scan(&r.ID, &r.WorkspaceID, &r.Status, &r.DraftID, &r.StepIndex, &r.Log, &r.Error, &r.UpdatedAt)
	if err != nil {
		return nil, nil
	}
	return &r, nil
}

func (m *Memory) WorkflowRunByID(_ context.Context, workspaceID, id string) (*WorkflowRunRow, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.WorkflowRuns != nil {
		if r, ok := m.WorkflowRuns[id]; ok && r.WorkspaceID == workspaceID {
			c := r
			return &c, nil
		}
	}
	return nil, nil
}
