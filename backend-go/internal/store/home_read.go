package store

import (
	"context"
	"time"
)

// 工作台读面：待办（TaskItem 200+未完成数）、租户套餐（试用进度用）、租户模型渠道（可选模型）。

type TaskRow struct {
	ID, Title, Source string
	Done              bool
	CreatedAt         time.Time
}

type TenantProviderRow struct {
	ID, Label, Vendor, Model, Region, Status string
	IsDefault                                bool
}

type HomeStore interface {
	TasksList(ctx context.Context, workspaceID string, take int) ([]TaskRow, error)
	TasksOpenCount(ctx context.Context, workspaceID string) (int, error)
	TaskCreate(ctx context.Context, workspaceID, title string) (string, error)
	TaskToggle(ctx context.Context, workspaceID, id string, done bool) (bool, error)
	TenantPlan(ctx context.Context, tenantID string) (plan string, expiresAt *time.Time, err error)
	TenantProviders(ctx context.Context, tenantID string) ([]TenantProviderRow, error)
}

func (p *Postgres) TasksList(ctx context.Context, workspaceID string, take int) ([]TaskRow, error) {
	rows, err := p.Pool.Query(ctx, `SELECT id,title,done,COALESCE(source,''),"createdAt" FROM "TaskItem" WHERE "workspaceId"=$1 ORDER BY "createdAt" DESC LIMIT $2`, workspaceID, take)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []TaskRow{}
	for rows.Next() {
		var t TaskRow
		if err := rows.Scan(&t.ID, &t.Title, &t.Done, &t.Source, &t.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (p *Postgres) TasksOpenCount(ctx context.Context, workspaceID string) (int, error) {
	var n int
	err := p.Pool.QueryRow(ctx, `SELECT count(*) FROM "TaskItem" WHERE "workspaceId"=$1 AND done=false`, workspaceID).Scan(&n)
	return n, err
}

func (p *Postgres) TaskCreate(ctx context.Context, workspaceID, title string) (string, error) {
	id := newCUIDish()
	_, err := p.Pool.Exec(ctx, `INSERT INTO "TaskItem"(id,"workspaceId",title,source) VALUES($1,$2,$3,'user')`, id, workspaceID, title)
	return id, err
}

func (p *Postgres) TaskToggle(ctx context.Context, workspaceID, id string, done bool) (bool, error) {
	tag, err := p.Pool.Exec(ctx, `UPDATE "TaskItem" SET done=$3 WHERE id=$1 AND "workspaceId"=$2`, id, workspaceID, done)
	return tag.RowsAffected() > 0, err
}

func (p *Postgres) TenantPlan(ctx context.Context, tenantID string) (string, *time.Time, error) {
	var plan string
	var exp *time.Time
	err := p.Pool.QueryRow(ctx, `SELECT COALESCE(plan,''),"planExpiresAt" FROM "Tenant" WHERE id=$1`, tenantID).Scan(&plan, &exp)
	if err != nil {
		return "", nil, nil
	}
	return plan, exp, nil
}

func (p *Postgres) TenantProviders(ctx context.Context, tenantID string) ([]TenantProviderRow, error) {
	rows, err := p.Pool.Query(ctx, `SELECT id,COALESCE(label,''),vendor,COALESCE(model,''),COALESCE(region,''),COALESCE(status,''),"isDefault" FROM "ModelProvider" WHERE "tenantId"=$1 AND COALESCE(status,'')<>'failed' ORDER BY "isDefault" DESC, "createdAt" ASC`, tenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []TenantProviderRow{}
	for rows.Next() {
		var r TenantProviderRow
		if err := rows.Scan(&r.ID, &r.Label, &r.Vendor, &r.Model, &r.Region, &r.Status, &r.IsDefault); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (m *Memory) TasksList(_ context.Context, workspaceID string, take int) ([]TaskRow, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []TaskRow{}
	for _, t := range m.TasksSeed {
		if t.WorkspaceID == workspaceID {
			out = append(out, t.Row)
		}
	}
	if len(out) > take {
		out = out[:take]
	}
	return out, nil
}

func (m *Memory) TasksOpenCount(_ context.Context, workspaceID string) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := 0
	for _, t := range m.TasksSeed {
		if t.WorkspaceID == workspaceID && !t.Row.Done {
			n++
		}
	}
	return n, nil
}

func (m *Memory) TaskCreate(_ context.Context, workspaceID, title string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	id := newCUIDish()
	row := struct {
		WorkspaceID string
		Row         TaskRow
	}{workspaceID, TaskRow{ID: id, Title: title, Source: "user", CreatedAt: time.Now()}}
	m.TasksSeed = append([]struct {
		WorkspaceID string
		Row         TaskRow
	}{row}, m.TasksSeed...)
	return id, nil
}

func (m *Memory) TaskToggle(_ context.Context, workspaceID, id string, done bool) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.TasksSeed {
		if m.TasksSeed[i].Row.ID == id && m.TasksSeed[i].WorkspaceID == workspaceID {
			m.TasksSeed[i].Row.Done = done
			return true, nil
		}
	}
	return false, nil
}

func (m *Memory) TenantPlan(_ context.Context, tenantID string) (string, *time.Time, error) {
	if p, ok := m.TenantPlanSeed[tenantID]; ok {
		return p.Plan, p.ExpiresAt, nil
	}
	return "", nil, nil
}

func (m *Memory) TenantProviders(_ context.Context, tenantID string) ([]TenantProviderRow, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []TenantProviderRow{}
	for _, pr := range m.ProvidersSeed {
		if pr.TenantID == tenantID && pr.Row.Status != "failed" {
			out = append(out, pr.Row)
		}
	}
	return out, nil
}
