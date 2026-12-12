package store

// 保存人设时的预装副作用（轮16 组2）：对位 lib/skills preinstallSkillsForPlatforms 与
// lib/workflow/market preinstallBuiltinTemplates。只在该租户从未装过时生效，失败静默（调用方忽略错误）。

import "context"

type PreinstallStore interface {
	SkillInstallCount(ctx context.Context, tenantID string) (int, error)
	GlobalSkillIDsForPlatforms(ctx context.Context, platforms []string) ([]string, error)
	WorkflowInstallCount(ctx context.Context, tenantID string) (int, error)
	BuiltinTemplateIDs(ctx context.Context) ([]string, error)
}

func (p *Postgres) SkillInstallCount(ctx context.Context, tenantID string) (int, error) {
	var n int
	err := p.Pool.QueryRow(ctx, `SELECT count(*) FROM "SkillInstall" WHERE "tenantId"=$1`, tenantID).Scan(&n)
	return n, err
}

func (p *Postgres) GlobalSkillIDsForPlatforms(ctx context.Context, platforms []string) ([]string, error) {
	rows, err := p.Pool.Query(ctx, `SELECT id FROM "ContentSkill" WHERE "tenantId" IS NULL AND enabled=true AND platform = ANY($1) AND category<>'visual'`, platforms)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

func (p *Postgres) WorkflowInstallCount(ctx context.Context, tenantID string) (int, error) {
	var n int
	err := p.Pool.QueryRow(ctx, `SELECT count(*) FROM "WorkflowInstall" WHERE "tenantId"=$1`, tenantID).Scan(&n)
	return n, err
}

func (p *Postgres) BuiltinTemplateIDs(ctx context.Context) ([]string, error) {
	rows, err := p.Pool.Query(ctx, `SELECT id FROM "WorkflowTemplate" WHERE "isBuiltin"=true AND enabled=true`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// ── Memory ──

func (m *Memory) SkillInstallCount(_ context.Context, tenantID string) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := 0
	for k, v := range m.SkillInstalls {
		if v && len(k) > len(tenantID) && k[:len(tenantID)] == tenantID {
			n++
		}
	}
	return n, nil
}

func (m *Memory) GlobalSkillIDsForPlatforms(_ context.Context, platforms []string) ([]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	set := map[string]bool{}
	for _, p := range platforms {
		set[p] = true
	}
	out := []string{}
	for _, s := range m.Skills {
		if s.TenantID == nil && s.Enabled && s.Category != "visual" && set[s.Platform] {
			out = append(out, s.ID)
		}
	}
	return out, nil
}

func (m *Memory) WorkflowInstallCount(_ context.Context, tenantID string) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := 0
	for k, v := range m.WfInstalls {
		if v && len(k) > len(tenantID) && k[:len(tenantID)] == tenantID {
			n++
		}
	}
	return n, nil
}

func (m *Memory) BuiltinTemplateIDs(_ context.Context) ([]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []string{}
	for _, t := range m.WfTemplates {
		if t.IsBuiltin && t.Enabled {
			out = append(out, t.ID)
		}
	}
	return out, nil
}
