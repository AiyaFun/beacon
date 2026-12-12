package store

import "context"

func (p *Postgres) scanSkill(ctx context.Context, q string, args ...any) (*ContentSkillRec, error) {
	var s ContentSkillRec
	err := p.Pool.QueryRow(ctx, q, args...).Scan(&s.ID, &s.TenantID, &s.Slug, &s.Name, &s.Description, &s.Emoji, &s.Platform, &s.Category, &s.PromptTemplate, &s.OutputKind, &s.Version, &s.SourceAuthor, &s.IsBuiltin, &s.Enabled)
	if err != nil {
		return nil, nil
	}
	return &s, nil
}

const skillCols = `id,"tenantId",slug,name,description,emoji,platform,category,"promptTemplate","outputKind",version,"sourceAuthor","isBuiltin",enabled`

func (p *Postgres) GetSkill(ctx context.Context, id string) (*ContentSkillRec, error) {
	return p.scanSkill(ctx, `SELECT `+skillCols+` FROM "ContentSkill" WHERE id=$1`, id)
}
func (p *Postgres) ExportSkill(ctx context.Context, tenantID, id string) (*ContentSkillRec, error) {
	return p.scanSkill(ctx, `SELECT `+skillCols+` FROM "ContentSkill" WHERE id=$1 AND ("tenantId"=$2 OR "isBuiltin"=true)`, id, tenantID)
}
func (p *Postgres) InstallSkill(ctx context.Context, tenantID, skillID string) error {
	_, err := p.Pool.Exec(ctx, `INSERT INTO "SkillInstall"(id,"tenantId","skillId",enabled) VALUES($1,$2,$3,true) ON CONFLICT ("tenantId","skillId") DO UPDATE SET enabled=true`, newCUIDish(), tenantID, skillID)
	return err
}
func (p *Postgres) UninstallSkill(ctx context.Context, tenantID, skillID string) error {
	_, err := p.Pool.Exec(ctx, `DELETE FROM "SkillInstall" WHERE "tenantId"=$1 AND "skillId"=$2`, tenantID, skillID)
	return err
}
func (p *Postgres) CreateSkill(ctx context.Context, rec ContentSkillRec) (string, error) {
	id := newCUIDish()
	_, err := p.Pool.Exec(ctx, `INSERT INTO "ContentSkill"(id,"tenantId",slug,name,description,emoji,platform,category,"promptTemplate","outputKind","isBuiltin") VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,false)`,
		id, rec.TenantID, rec.Slug, rec.Name, rec.Description, rec.Emoji, rec.Platform, rec.Category, rec.PromptTemplate, rec.OutputKind)
	if err != nil {
		return "", err
	}
	return id, nil
}
func (p *Postgres) DeleteProcedure(ctx context.Context, ws, id string) (bool, error) {
	tag, err := p.Pool.Exec(ctx, `DELETE FROM "ProcedureSkill" WHERE id=$1 AND "workspaceId"=$2`, id, ws)
	return tag.RowsAffected() > 0, err
}
func (p *Postgres) DeleteRecipe(ctx context.Context, ws, id string) (bool, error) {
	tag, err := p.Pool.Exec(ctx, `DELETE FROM "ScrapeRecipe" WHERE id=$1 AND "workspaceId"=$2`, id, ws)
	return tag.RowsAffected() > 0, err
}
func (p *Postgres) GetAiToolStatus(ctx context.Context, ws, id string) (string, bool, error) {
	var st string
	err := p.Pool.QueryRow(ctx, `SELECT status FROM "AgentToolDef" WHERE id=$1 AND "workspaceId"=$2`, id, ws).Scan(&st)
	if err != nil {
		return "", false, nil
	}
	return st, true, nil
}
func (p *Postgres) SetAiToolStatus(ctx context.Context, ws, id, status string) (bool, error) {
	tag, err := p.Pool.Exec(ctx, `UPDATE "AgentToolDef" SET status=$3,"updatedAt"=now() WHERE id=$1 AND "workspaceId"=$2`, id, ws, status)
	return tag.RowsAffected() > 0, err
}
func (p *Postgres) DeleteAiTool(ctx context.Context, ws, id string) (bool, error) {
	tag, err := p.Pool.Exec(ctx, `DELETE FROM "AgentToolDef" WHERE id=$1 AND "workspaceId"=$2`, id, ws)
	return tag.RowsAffected() > 0, err
}

func (p *Postgres) SkillInstalled(ctx context.Context, tenantID, skillID string) (bool, error) {
	var enabled bool
	err := p.Pool.QueryRow(ctx, `SELECT enabled FROM "SkillInstall" WHERE "tenantId"=$1 AND "skillId"=$2`, tenantID, skillID).Scan(&enabled)
	if err != nil {
		return false, nil
	}
	return enabled, nil
}
