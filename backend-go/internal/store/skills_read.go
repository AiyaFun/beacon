package store

import (
	"context"
	"encoding/json"
	"time"
)

// skills 页读面：技能全量（内置+本租户，对位 listSkillsForTenant）+做法技能+采集配方
// （含最近一条记录）+AI 自写工具（代码随页，与 TS 审核台同源）。

type SkillFull struct {
	ContentSkillRec
	Installed bool `json:"installed"`
	Enabled   bool `json:"enabled"`
}

type ProcedureFull struct {
	ID, Name, Description string
	Steps                 []map[string]string
	UsedCount             int
	ToolAllowlist         []string
	UpdatedAt             time.Time
}

type RecipeFull struct {
	labelOf                  map[string]string
	ID, Name, Origin, Status string
	Version, FailCount       int
	Fields                   []string
	LastAt                   *time.Time
	LastGot, LastWant        int
	LastRowCount             int
	LastPairs                [][2]string
	Total                    int
}

type AiToolFull struct {
	ID, Name, Label, Description string
	Uses                         []string
	Code, Status                 string
	Write, Costly, Contract      bool
	UsedCount                    int
	LastError                    *string
	CreatedAt                    time.Time
}

type SkillsPageStore interface {
	SkillsAll(ctx context.Context, tenantID string) ([]SkillFull, error)
	ProceduresFull(ctx context.Context, workspaceID string) ([]ProcedureFull, error)
	RecipesFull(ctx context.Context, workspaceID string) ([]RecipeFull, error)
	AiToolsFull(ctx context.Context, workspaceID string) ([]AiToolFull, error)
}

func (p *Postgres) SkillsAll(ctx context.Context, tenantID string) ([]SkillFull, error) {
	rows, err := p.Pool.Query(ctx, `SELECT s.id,s.slug,s.name,s.description,s.emoji,s.platform,s.category,s."outputKind",s."isBuiltin",
		i.id IS NOT NULL, COALESCE(i.enabled,false)
		FROM "ContentSkill" s LEFT JOIN "SkillInstall" i ON i."skillId"=s.id AND i."tenantId"=$1
		WHERE s.enabled=true AND (s."tenantId" IS NULL AND s."isBuiltin"=true OR s."tenantId"=$1)
		ORDER BY s."isBuiltin" DESC, s."createdAt" ASC`, tenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []SkillFull{}
	for rows.Next() {
		var s SkillFull
		if err := rows.Scan(&s.ID, &s.Slug, &s.Name, &s.Description, &s.Emoji, &s.Platform, &s.Category, &s.OutputKind, &s.IsBuiltin, &s.Installed, &s.Enabled); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

func (p *Postgres) ProceduresFull(ctx context.Context, workspaceID string) ([]ProcedureFull, error) {
	rows, err := p.Pool.Query(ctx, `SELECT id,name,description,steps,"usedCount",COALESCE("toolAllowlist",''),"updatedAt" FROM "ProcedureSkill" WHERE "workspaceId"=$1 ORDER BY "usedCount" DESC, "createdAt" DESC LIMIT 50`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ProcedureFull{}
	for rows.Next() {
		var pf ProcedureFull
		var steps, allow string
		if err := rows.Scan(&pf.ID, &pf.Name, &pf.Description, &steps, &pf.UsedCount, &allow, &pf.UpdatedAt); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(allow), &pf.ToolAllowlist)
		if pf.ToolAllowlist == nil {
			pf.ToolAllowlist = []string{}
		}
		_ = json.Unmarshal([]byte(steps), &pf.Steps)
		if pf.Steps == nil {
			pf.Steps = []map[string]string{}
		}
		out = append(out, pf)
	}
	return out, rows.Err()
}

func (p *Postgres) RecipesFull(ctx context.Context, workspaceID string) ([]RecipeFull, error) {
	rows, err := p.Pool.Query(ctx, `SELECT id,name,origin,status,version,"failCount",fields FROM "ScrapeRecipe" WHERE "workspaceId"=$1 ORDER BY "updatedAt" DESC LIMIT 50`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []RecipeFull{}
	ids := []string{}
	for rows.Next() {
		var rf RecipeFull
		var fields string
		if err := rows.Scan(&rf.ID, &rf.Name, &rf.Origin, &rf.Status, &rf.Version, &rf.FailCount, &fields); err != nil {
			return nil, err
		}
		var fs []struct {
			Key   string `json:"key"`
			Label string `json:"label"`
		}
		_ = json.Unmarshal([]byte(fields), &fs)
		labelOf := map[string]string{}
		for _, f := range fs {
			rf.Fields = append(rf.Fields, f.Label)
			labelOf[f.Key] = f.Label
		}
		rf.labelOf = labelOf
		ids = append(ids, rf.ID)
		out = append(out, rf)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return out, nil
	}
	// 最近记录（200 条内取每配方首条）+总条数
	recRows, err := p.Pool.Query(ctx, `SELECT "recipeId","capturedAt",values,got,want,"rowCount" FROM "ScrapeRecord" WHERE "workspaceId"=$1 AND "recipeId"=ANY($2) ORDER BY "capturedAt" DESC LIMIT 200`, workspaceID, ids)
	if err == nil {
		defer recRows.Close()
		seen := map[string]bool{}
		for recRows.Next() {
			var rid, values string
			var at time.Time
			var got, want, rc int
			if err := recRows.Scan(&rid, &at, &values, &got, &want, &rc); err != nil {
				continue
			}
			if seen[rid] {
				continue
			}
			seen[rid] = true
			for i := range out {
				if out[i].ID == rid {
					t2 := at
					out[i].LastAt = &t2
					out[i].LastGot, out[i].LastWant, out[i].LastRowCount = got, want, rc
					var kv map[string]string
					_ = json.Unmarshal([]byte(values), &kv)
					for k, v := range kv {
						lbl := out[i].labelOf[k]
						if lbl == "" {
							lbl = k
						}
						out[i].LastPairs = append(out[i].LastPairs, [2]string{lbl, v})
						if len(out[i].LastPairs) >= 4 {
							break
						}
					}
				}
			}
		}
	}
	countRows, err := p.Pool.Query(ctx, `SELECT "recipeId", COUNT(*) FROM "ScrapeRecord" WHERE "workspaceId"=$1 AND "recipeId"=ANY($2) GROUP BY "recipeId"`, workspaceID, ids)
	if err == nil {
		defer countRows.Close()
		for countRows.Next() {
			var rid string
			var n int
			if err := countRows.Scan(&rid, &n); err == nil {
				for i := range out {
					if out[i].ID == rid {
						out[i].Total = n
					}
				}
			}
		}
	}
	return out, nil
}

func (p *Postgres) AiToolsFull(ctx context.Context, workspaceID string) ([]AiToolFull, error) {
	rows, err := p.Pool.Query(ctx, `SELECT id,name,label,description,uses,code,status,write,costly,contract,"usedCount","lastError","createdAt" FROM "AgentToolDef" WHERE "workspaceId"=$1 ORDER BY "createdAt" DESC`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AiToolFull{}
	for rows.Next() {
		var t AiToolFull
		var uses string
		if err := rows.Scan(&t.ID, &t.Name, &t.Label, &t.Description, &uses, &t.Code, &t.Status, &t.Write, &t.Costly, &t.Contract, &t.UsedCount, &t.LastError, &t.CreatedAt); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(uses), &t.Uses)
		if t.Uses == nil {
			t.Uses = []string{}
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (m *Memory) SkillsAll(_ context.Context, tenantID string) ([]SkillFull, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []SkillFull{}
	for _, s := range m.Skills {
		if !s.Enabled {
			continue
		}
		if !(s.TenantID == nil && s.IsBuiltin || s.TenantID != nil && *s.TenantID == tenantID) {
			continue
		}
		inst := m.SkillInstalls[tenantID+"|"+s.ID]
		out = append(out, SkillFull{ContentSkillRec: s, Installed: inst, Enabled: inst})
	}
	return out, nil
}

func (m *Memory) ProceduresFull(_ context.Context, workspaceID string) ([]ProcedureFull, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []ProcedureFull{}
	for _, pf := range m.ProceduresSeed {
		if pf.WorkspaceID == workspaceID {
			out = append(out, pf.Row)
		}
	}
	return out, nil
}

func (m *Memory) RecipesFull(_ context.Context, workspaceID string) ([]RecipeFull, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []RecipeFull{}
	for _, rf := range m.RecipesSeed {
		if rf.WorkspaceID == workspaceID {
			out = append(out, rf.Row)
		}
	}
	return out, nil
}

func (m *Memory) AiToolsFull(_ context.Context, workspaceID string) ([]AiToolFull, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []AiToolFull{}
	for _, t := range m.AiToolsSeed {
		if t.WorkspaceID == workspaceID {
			out = append(out, t.Row)
		}
	}
	return out, nil
}
