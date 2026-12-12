package store

import "context"

const wfCols = `id,"tenantId",slug,name,description,emoji,category,persona,requires,steps,mode,"agentConfig","isBuiltin",enabled,"createdBy"`

func (p *Postgres) scanTemplate(ctx context.Context, q string, args ...any) (*WfTemplateRec, error) {
	var t WfTemplateRec
	err := p.Pool.QueryRow(ctx, q, args...).Scan(&t.ID, &t.TenantID, &t.Slug, &t.Name, &t.Description, &t.Emoji, &t.Category, &t.Persona, &t.Requires, &t.Steps, &t.Mode, &t.AgentConfig, &t.IsBuiltin, &t.Enabled, &t.CreatedBy)
	if err != nil {
		return nil, nil
	}
	return &t, nil
}
func (p *Postgres) GetTemplate(ctx context.Context, id string) (*WfTemplateRec, error) {
	return p.scanTemplate(ctx, `SELECT `+wfCols+` FROM "WorkflowTemplate" WHERE id=$1`, id)
}
func (p *Postgres) TemplateVisible(ctx context.Context, tenantID, id string, enabledOnly bool) (*WfTemplateRec, error) {
	q := `SELECT ` + wfCols + ` FROM "WorkflowTemplate" WHERE id=$1 AND ("isBuiltin"=true OR "tenantId"=$2)`
	if enabledOnly {
		q += ` AND enabled=true`
	}
	return p.scanTemplate(ctx, q, id, tenantID)
}
func (p *Postgres) TemplateSlugVisible(ctx context.Context, tenantID, slug string) (bool, error) {
	var n int
	err := p.Pool.QueryRow(ctx, `SELECT count(*) FROM "WorkflowTemplate" WHERE slug=$1 AND enabled=true AND ("isBuiltin"=true OR "tenantId"=$2)`, slug, tenantID).Scan(&n)
	return n > 0, err
}
func (p *Postgres) InstallTemplate(ctx context.Context, tenantID, templateID string) error {
	_, err := p.Pool.Exec(ctx, `INSERT INTO "WorkflowInstall"(id,"tenantId","templateId",enabled) VALUES($1,$2,$3,true) ON CONFLICT ("tenantId","templateId") DO UPDATE SET enabled=true`, newCUIDish(), tenantID, templateID)
	return err
}
func (p *Postgres) UninstallTemplate(ctx context.Context, tenantID, templateID string) error {
	_, err := p.Pool.Exec(ctx, `UPDATE "WorkflowInstall" SET enabled=false WHERE "tenantId"=$1 AND "templateId"=$2`, tenantID, templateID)
	return err
}
func (p *Postgres) SlugExists(ctx context.Context, slug string) (bool, error) {
	var n int
	err := p.Pool.QueryRow(ctx, `SELECT count(*) FROM "WorkflowTemplate" WHERE slug=$1`, slug).Scan(&n)
	return n > 0, err
}
func (p *Postgres) CreateTemplate(ctx context.Context, rec WfTemplateRec) (string, error) {
	id := newCUIDish()
	_, err := p.Pool.Exec(ctx, `INSERT INTO "WorkflowTemplate"(id,"tenantId",slug,name,description,emoji,category,persona,requires,steps,mode,"agentConfig","isBuiltin","createdBy") VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,false,$13)`,
		id, rec.TenantID, rec.Slug, rec.Name, rec.Description, rec.Emoji, rec.Category, rec.Persona, rec.Requires, rec.Steps, rec.Mode, rec.AgentConfig, rec.CreatedBy)
	if err != nil {
		return "", err
	}
	return id, nil
}
func (p *Postgres) SetTemplatePersona(ctx context.Context, id, persona string) error {
	_, err := p.Pool.Exec(ctx, `UPDATE "WorkflowTemplate" SET persona=$2 WHERE id=$1`, id, persona)
	return err
}
func (p *Postgres) DeleteTemplate(ctx context.Context, tenantID, id string) (bool, error) {
	tag, err := p.Pool.Exec(ctx, `DELETE FROM "WorkflowTemplate" WHERE id=$1 AND "tenantId"=$2 AND "isBuiltin"=false`, id, tenantID)
	return tag.RowsAffected() > 0, err
}
func (p *Postgres) LedgerSet(ctx context.Context, ws, slug, key, value string) (bool, bool, error) {
	if value == "" {
		_, err := p.Pool.Exec(ctx, `DELETE FROM "AgentLedger" WHERE "workspaceId"=$1 AND "botSlug"=$2 AND kind='kv' AND key=$3`, ws, slug, key)
		return true, false, err
	}
	var exists int
	_ = p.Pool.QueryRow(ctx, `SELECT count(*) FROM "AgentLedger" WHERE "workspaceId"=$1 AND "botSlug"=$2 AND kind='kv' AND key=$3`, ws, slug, key).Scan(&exists)
	if exists == 0 {
		var n int
		_ = p.Pool.QueryRow(ctx, `SELECT count(*) FROM "AgentLedger" WHERE "workspaceId"=$1 AND "botSlug"=$2 AND kind='kv'`, ws, slug).Scan(&n)
		if n >= 30 {
			return false, true, nil
		}
	}
	_, err := p.Pool.Exec(ctx, `INSERT INTO "AgentLedger"(id,"workspaceId","botSlug",kind,key,value) VALUES($1,$2,$3,'kv',$4,$5) ON CONFLICT ("workspaceId","botSlug",kind,key) DO UPDATE SET value=$5,"updatedAt"=now()`, newCUIDish(), ws, slug, key, value)
	return false, false, err
}
func (p *Postgres) LedgerClearSeen(ctx context.Context, ws, slug string) (int, error) {
	tag, err := p.Pool.Exec(ctx, `DELETE FROM "AgentLedger" WHERE "workspaceId"=$1 AND "botSlug"=$2 AND kind='seen'`, ws, slug)
	return int(tag.RowsAffected()), err
}
func (p *Postgres) KnowledgeBind(ctx context.Context, rec KnowledgeRec) (string, error) {
	id := newCUIDish()
	err := p.Pool.QueryRow(ctx, `INSERT INTO "AgentKnowledgeBinding"(id,"workspaceId","templateId","sourceType","sourceId",purpose,priority,enabled,"createdBy") VALUES($1,$2,$3,$4,$5,$6,$7,true,$8) ON CONFLICT ("workspaceId","templateId","sourceType","sourceId") DO UPDATE SET purpose=$6,priority=$7,enabled=true,"updatedAt"=now() RETURNING id`,
		id, rec.WorkspaceID, rec.TemplateID, rec.SourceType, rec.SourceID, rec.Purpose, rec.Priority, rec.CreatedBy).Scan(&id)
	return id, err
}
func (p *Postgres) KnowledgeSetEnabled(ctx context.Context, ws, id string, enabled bool) (bool, error) {
	tag, err := p.Pool.Exec(ctx, `UPDATE "AgentKnowledgeBinding" SET enabled=$3,"updatedAt"=now() WHERE id=$1 AND "workspaceId"=$2`, id, ws, enabled)
	return tag.RowsAffected() > 0, err
}
func (p *Postgres) KnowledgeRemove(ctx context.Context, ws, id string) (bool, error) {
	tag, err := p.Pool.Exec(ctx, `DELETE FROM "AgentKnowledgeBinding" WHERE id=$1 AND "workspaceId"=$2`, id, ws)
	return tag.RowsAffected() > 0, err
}
func (p *Postgres) KnowledgeMaterialTypeExists(ctx context.Context, ws, typ string) (bool, error) {
	var n int
	err := p.Pool.QueryRow(ctx, `SELECT count(*) FROM "Material" WHERE type=$2 AND "accountId" IN (SELECT id FROM "CreatorAccount" WHERE "workspaceId"=$1)`, ws, typ).Scan(&n)
	return n > 0, err
}
func (p *Postgres) KnowledgeItemExists(ctx context.Context, ws, id string) (bool, error) {
	var n int
	err := p.Pool.QueryRow(ctx, `SELECT count(*) FROM "InspirationItem" WHERE id=$1 AND "workspaceId"=$2`, id, ws).Scan(&n)
	return n > 0, err
}

const presetCols = `id,"tenantId","workspaceId",title,goal,"agentTemplateId",COALESCE("authMode",'confirm_each'),"preauthorizedTools","providerId",enabled,"createdBy"`

func (p *Postgres) scanPreset(ctx context.Context, q string, args ...any) (*PresetRec, error) {
	var pr PresetRec
	err := p.Pool.QueryRow(ctx, q, args...).Scan(&pr.ID, &pr.TenantID, &pr.WorkspaceID, &pr.Title, &pr.Goal, &pr.AgentTemplateID, &pr.AuthMode, &pr.PreauthorizedTools, &pr.ProviderID, &pr.Enabled, &pr.CreatedBy)
	if err != nil {
		return nil, nil
	}
	return &pr, nil
}
func (p *Postgres) PresetCreate(ctx context.Context, rec PresetRec) (string, error) {
	id := newCUIDish()
	_, err := p.Pool.Exec(ctx, `INSERT INTO "TaskPreset"(id,"tenantId","workspaceId",title,goal,"agentTemplateId","authMode","preauthorizedTools","providerId","createdBy") VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`,
		id, rec.TenantID, rec.WorkspaceID, rec.Title, rec.Goal, rec.AgentTemplateID, rec.AuthMode, rec.PreauthorizedTools, rec.ProviderID, rec.CreatedBy)
	if err != nil {
		return "", err
	}
	return id, nil
}
func (p *Postgres) PresetUpdate(ctx context.Context, rec PresetRec) (bool, error) {
	tag, err := p.Pool.Exec(ctx, `UPDATE "TaskPreset" SET title=$3,goal=$4,"agentTemplateId"=$5,"authMode"=$6,"preauthorizedTools"=$7,"providerId"=$8,"updatedAt"=now() WHERE id=$1 AND "workspaceId"=$2`,
		rec.ID, rec.WorkspaceID, rec.Title, rec.Goal, rec.AgentTemplateID, rec.AuthMode, rec.PreauthorizedTools, rec.ProviderID)
	return tag.RowsAffected() > 0, err
}
func (p *Postgres) PresetToggle(ctx context.Context, ws, id string, enabled bool) (bool, error) {
	tag, err := p.Pool.Exec(ctx, `UPDATE "TaskPreset" SET enabled=$3,"updatedAt"=now() WHERE id=$1 AND "workspaceId"=$2`, id, ws, enabled)
	return tag.RowsAffected() > 0, err
}
func (p *Postgres) PresetDelete(ctx context.Context, ws, id string) (bool, error) {
	tag, err := p.Pool.Exec(ctx, `DELETE FROM "TaskPreset" WHERE id=$1 AND "workspaceId"=$2`, id, ws)
	return tag.RowsAffected() > 0, err
}
func (p *Postgres) PresetFind(ctx context.Context, ws, id string) (*PresetRec, error) {
	return p.scanPreset(ctx, `SELECT `+presetCols+` FROM "TaskPreset" WHERE id=$1 AND "workspaceId"=$2`, id, ws)
}
func (p *Postgres) PresetFindByTemplateTitle(ctx context.Context, ws, templateID, title string) (*PresetRec, error) {
	return p.scanPreset(ctx, `SELECT `+presetCols+` FROM "TaskPreset" WHERE "workspaceId"=$1 AND "agentTemplateId"=$2 AND title=$3`, ws, templateID, title)
}
func (p *Postgres) PresetEnable(ctx context.Context, id string) error {
	_, err := p.Pool.Exec(ctx, `UPDATE "TaskPreset" SET enabled=true,"updatedAt"=now() WHERE id=$1`, id)
	return err
}
func (p *Postgres) ProviderExists(ctx context.Context, tenantID, id string) (bool, error) {
	var n int
	err := p.Pool.QueryRow(ctx, `SELECT count(*) FROM "ModelProvider" WHERE id=$1 AND "tenantId"=$2 AND status<>'failed'`, id, tenantID).Scan(&n)
	return n > 0, err
}

const schedCols = `id,"workspaceId","accountId","targetKind","taskPresetId","templateId","atHour","atMinute",weekdays,"providerId",enabled,"failStreak","lastRunDay","lastStatus","lastError",COALESCE("createdBy",'')`

func (p *Postgres) scanSchedule(ctx context.Context, q string, args ...any) (*ScheduleRec, error) {
	var sc ScheduleRec
	err := p.Pool.QueryRow(ctx, q, args...).Scan(&sc.ID, &sc.WorkspaceID, &sc.AccountID, &sc.TargetKind, &sc.TaskPresetID, &sc.TemplateID, &sc.AtHour, &sc.AtMinute, &sc.Weekdays, &sc.ProviderID, &sc.Enabled, &sc.FailStreak, &sc.LastRunDay, &sc.LastStatus, &sc.LastError, &sc.CreatedBy)
	if err != nil {
		return nil, nil
	}
	return &sc, nil
}
func (p *Postgres) ScheduleCount(ctx context.Context, ws string) (int, error) {
	var n int
	err := p.Pool.QueryRow(ctx, `SELECT count(*) FROM "ScheduledAgent" WHERE "workspaceId"=$1`, ws).Scan(&n)
	return n, err
}
func (p *Postgres) ScheduleCreate(ctx context.Context, rec ScheduleRec) (string, error) {
	id := newCUIDish()
	_, err := p.Pool.Exec(ctx, `INSERT INTO "ScheduledAgent"(id,"workspaceId","accountId","targetKind","taskPresetId","templateId","atHour","atMinute",weekdays,"providerId","createdBy") VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)`,
		id, rec.WorkspaceID, rec.AccountID, rec.TargetKind, rec.TaskPresetID, rec.TemplateID, rec.AtHour, rec.AtMinute, rec.Weekdays, rec.ProviderID, rec.CreatedBy)
	if err != nil {
		return "", err
	}
	return id, nil
}
func (p *Postgres) ScheduleGet(ctx context.Context, ws, id string) (*ScheduleRec, error) {
	return p.scanSchedule(ctx, `SELECT `+schedCols+` FROM "ScheduledAgent" WHERE id=$1 AND "workspaceId"=$2`, id, ws)
}
func (p *Postgres) ScheduleSetProvider(ctx context.Context, ws, id string, provider *string) (bool, error) {
	tag, err := p.Pool.Exec(ctx, `UPDATE "ScheduledAgent" SET "providerId"=$3 WHERE id=$1 AND "workspaceId"=$2`, id, ws, provider)
	return tag.RowsAffected() > 0, err
}
func (p *Postgres) ScheduleToggle(ctx context.Context, ws, id string, enabled bool) (bool, error) {
	var tag interface{ RowsAffected() int64 }
	var err error
	if enabled {
		t, e := p.Pool.Exec(ctx, `UPDATE "ScheduledAgent" SET enabled=true,"failStreak"=0,"lastError"=NULL WHERE id=$1 AND "workspaceId"=$2`, id, ws)
		tag, err = t, e
	} else {
		t, e := p.Pool.Exec(ctx, `UPDATE "ScheduledAgent" SET enabled=false WHERE id=$1 AND "workspaceId"=$2`, id, ws)
		tag, err = t, e
	}
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, nil
}
func (p *Postgres) ScheduleDelete(ctx context.Context, ws, id string) (bool, error) {
	tag, err := p.Pool.Exec(ctx, `DELETE FROM "ScheduledAgent" WHERE id=$1 AND "workspaceId"=$2`, id, ws)
	return tag.RowsAffected() > 0, err
}
func (p *Postgres) ScheduleSkipToday(ctx context.Context, ws, id, today string) (bool, error) {
	tag, err := p.Pool.Exec(ctx, `UPDATE "ScheduledAgent" SET "lastRunDay"=$3,"lastStatus"='skipped_manual',"lastError"=NULL WHERE id=$1 AND "workspaceId"=$2 AND "lastRunDay" IS DISTINCT FROM $3`, id, ws, today)
	return tag.RowsAffected() > 0, err
}
func (p *Postgres) ScheduleFindByPreset(ctx context.Context, ws, presetID string) (*ScheduleRec, error) {
	return p.scanSchedule(ctx, `SELECT `+schedCols+` FROM "ScheduledAgent" WHERE "workspaceId"=$1 AND "targetKind"='task' AND "taskPresetId"=$2`, ws, presetID)
}
func (p *Postgres) ScheduleEnable(ctx context.Context, id string) error {
	_, err := p.Pool.Exec(ctx, `UPDATE "ScheduledAgent" SET enabled=true,"failStreak"=0 WHERE id=$1`, id)
	return err
}
func (p *Postgres) WorkflowInstallEnabled(ctx context.Context, tenantID, templateID string) (bool, error) {
	var n int
	err := p.Pool.QueryRow(ctx, `SELECT count(*) FROM "WorkflowInstall" WHERE "tenantId"=$1 AND "templateId"=$2 AND enabled=true`, tenantID, templateID).Scan(&n)
	return n > 0, err
}

func (p *Postgres) ScheduleMarkDispatched(ctx context.Context, ws, id, today string, countsAsToday bool) (bool, error) {
	q := `UPDATE "ScheduledAgent" SET "lastRunAt"=now(),"lastStatus"='running',"lastError"=NULL WHERE id=$1 AND "workspaceId"=$2`
	args := []any{id, ws}
	if countsAsToday {
		q = `UPDATE "ScheduledAgent" SET "lastRunAt"=now(),"lastStatus"='running',"lastError"=NULL,"lastRunDay"=$3 WHERE id=$1 AND "workspaceId"=$2`
		args = append(args, today)
	}
	tag, err := p.Pool.Exec(ctx, q, args...)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, nil
}

func (p *Postgres) ScheduleSetLastStatus(ctx context.Context, ws, id, status string, errText *string) (bool, error) {
	tag, err := p.Pool.Exec(ctx, `UPDATE "ScheduledAgent" SET "lastRunAt"=now(),"lastStatus"=$3,"lastError"=$4 WHERE id=$1 AND "workspaceId"=$2`, id, ws, status, errText)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, nil
}
