package store

import (
	"context"
	"fmt"
	"strings"
	"time"
)

func (p *Postgres) ListAgentTopics(ctx context.Context, accountID, state string, limit int) ([]AgentTopicRow, error) {
	rows, err := p.Pool.Query(ctx, `SELECT id,"accountId",title,angle,state,"totalScore",mocked FROM "TopicIdea" WHERE "accountId"=$1 AND ($2='' OR state=$2) ORDER BY "totalScore" DESC LIMIT $3`, accountID, state, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AgentTopicRow{}
	for rows.Next() {
		var r AgentTopicRow
		if err := rows.Scan(&r.ID, &r.AccountID, &r.Title, &r.Angle, &r.State, &r.TotalScore, &r.Mocked); err == nil {
			out = append(out, r)
		}
	}
	return out, rows.Err()
}

func (p *Postgres) CreateAgentTopics(ctx context.Context, accountID string, rows []AgentTopicRow) ([]AgentTopicRow, error) {
	out := []AgentTopicRow{}
	for _, r := range rows {
		id := agentStepID()
		if r.State == "" {
			r.State = "recommended"
		}
		srcType := r.SourceType
		if srcType == "" {
			srcType = "hot"
		}
		queue := r.Queue
		if queue == "" {
			queue = "today"
		}
		scores := r.Scores
		if scores == "" {
			scores = "{}"
		}
		var rationalePtr, evPtr, winPtr, shapePtr *string
		if strings.TrimSpace(r.Rationale) != "" {
			v := r.Rationale
			rationalePtr = &v
		}
		if strings.TrimSpace(r.Evidence) != "" {
			v := r.Evidence
			evPtr = &v
		}
		if strings.TrimSpace(r.WindowHint) != "" {
			v := r.WindowHint
			winPtr = &v
		}
		if strings.TrimSpace(r.AngleShape) != "" {
			v := r.AngleShape
			shapePtr = &v
		}
		if _, err := p.Pool.Exec(ctx, `INSERT INTO "TopicIdea"(id,"accountId",title,angle,state,"totalScore",mocked,"sourceType",queue,scores,rationale,evidence,"windowHint","angleShape","blueSea") VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15)`,
			id, accountID, r.Title, r.Angle, r.State, r.TotalScore, r.Mocked, srcType, queue, scores, rationalePtr, evPtr, winPtr, shapePtr, r.BlueSea); err != nil {
			return nil, err
		}
		r.ID, r.AccountID, r.SourceType, r.Queue, r.Scores = id, accountID, srcType, queue, scores
		out = append(out, r)
	}
	return out, nil
}

const agentDraftCols = `d.id,d."accountId",d.title,d.platform,d.status,d."topicId",d."updatedAt",COALESCE((SELECT content FROM "DraftVersion" v WHERE v."draftId"=d.id ORDER BY v.seq DESC LIMIT 1),''),(SELECT count(*) FROM "DraftVersion" v WHERE v."draftId"=d.id)`

func scanAgentDraft(row interface{ Scan(...any) error }) (*AgentDraftRow, error) {
	var r AgentDraftRow
	var vc int64
	if err := row.Scan(&r.ID, &r.AccountID, &r.Title, &r.Platform, &r.Status, &r.TopicID, &r.UpdatedAt, &r.Content, &vc); err != nil {
		return nil, nil
	}
	r.VersionCount = int(vc)
	return &r, nil
}

func (p *Postgres) ListAgentDrafts(ctx context.Context, workspaceID string, limit int) ([]AgentDraftRow, error) {
	rows, err := p.Pool.Query(ctx, `SELECT `+agentDraftCols+` FROM "Draft" d JOIN "CreatorAccount" a ON a.id=d."accountId" WHERE a."workspaceId"=$1 ORDER BY d."updatedAt" DESC LIMIT $2`, workspaceID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AgentDraftRow{}
	for rows.Next() {
		r, err := scanAgentDraft(rows)
		if err == nil && r != nil {
			r.WorkspaceID = workspaceID
			r.Content = ""
			out = append(out, *r)
		}
	}
	return out, rows.Err()
}

func (p *Postgres) GetAgentDraft(ctx context.Context, workspaceID, id string) (*AgentDraftRow, error) {
	r, err := scanAgentDraft(p.Pool.QueryRow(ctx, `SELECT `+agentDraftCols+` FROM "Draft" d JOIN "CreatorAccount" a ON a.id=d."accountId" WHERE d.id=$1 AND a."workspaceId"=$2`, id, workspaceID))
	if r != nil {
		r.WorkspaceID = workspaceID
	}
	return r, err
}

func (p *Postgres) CreateAgentDraft(ctx context.Context, workspaceID, accountID, title, platform, content string) (string, error) {
	// workspaceID 由 accountId 的归属承载（Draft 无 workspaceId 列）；调用方已按当前账号收窄。
	id := agentStepID()
	tx, err := p.Pool.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `INSERT INTO "Draft" (id,"accountId",title,platform,status) VALUES ($1,$2,$3,$4,'editing')`, id, accountID, title, platform); err != nil {
		return "", err
	}
	if content != "" {
		if _, err := tx.Exec(ctx, `INSERT INTO "DraftVersion" (id,"draftId",seq,"authorType",content,"diffFromPrev") VALUES ($1,$2,1,'ai',$3,'AI 助手按你的要求创建')`, agentStepID(), id, content); err != nil {
			return "", err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return "", err
	}
	return id, nil
}

func (p *Postgres) ListAgentHot(ctx context.Context, limit int) ([]AgentHotRow, error) {
	rows, err := p.Pool.Query(ctx, `SELECT id,source,title,rank,"isMock","fetchedAt",heat,lifecycle,"firstSeenAt","lastSeenAt",COALESCE("clusterId",'') FROM "HotItem" ORDER BY "fetchedAt" DESC, rank ASC LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AgentHotRow{}
	for rows.Next() {
		var r AgentHotRow
		if err := rows.Scan(&r.ID, &r.Source, &r.Title, &r.Rank, &r.IsMock, &r.FetchedAt, &r.Heat, &r.Lifecycle, &r.FirstSeenAt, &r.LastSeenAt, &r.ClusterID); err == nil {
			out = append(out, r)
		}
	}
	return out, rows.Err()
}

func (p *Postgres) ListAgentCompetitors(ctx context.Context, workspaceID string) ([]AgentCompetitorRow, error) {
	rows, err := p.Pool.Query(ctx, `SELECT w.id,c.id,c.platform,c.handle,c.name,w.label FROM "WatchlistItem" w JOIN "CompetitorAccount" c ON c.id=w."competitorId" WHERE w."workspaceId"=$1 ORDER BY w."addedAt" ASC`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AgentCompetitorRow{}
	for rows.Next() {
		var r AgentCompetitorRow
		if err := rows.Scan(&r.WatchID, &r.CompetitorID, &r.Platform, &r.Handle, &r.Name, &r.Label); err == nil {
			out = append(out, r)
		}
	}
	return out, rows.Err()
}

func (p *Postgres) AddAgentCompetitor(ctx context.Context, workspaceID, platform, handle, name, label string) (string, error) {
	var compID string
	err := p.Pool.QueryRow(ctx, `INSERT INTO "CompetitorAccount" (id,platform,handle,name) VALUES ($1,$2,$3,$4) ON CONFLICT (platform,handle) DO UPDATE SET name="CompetitorAccount".name RETURNING id`, agentStepID(), platform, handle, name).Scan(&compID)
	if err != nil {
		return "", err
	}
	var labelPtr *string
	if label != "" {
		labelPtr = &label
	}
	var watchID string
	err = p.Pool.QueryRow(ctx, `INSERT INTO "WatchlistItem" (id,"workspaceId","competitorId",label) VALUES ($1,$2,$3,$4) ON CONFLICT ("workspaceId","competitorId") DO UPDATE SET label="WatchlistItem".label RETURNING id`, agentStepID(), workspaceID, compID, labelPtr).Scan(&watchID)
	return watchID, err
}

func (p *Postgres) ListAgentAccounts(ctx context.Context, workspaceID string) ([]AgentAccountRow, error) {
	rows, err := p.Pool.Query(ctx, `SELECT id,"workspaceId",name,platform,handle FROM "CreatorAccount" WHERE "workspaceId"=$1 AND status='active' ORDER BY "createdAt" ASC`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AgentAccountRow{}
	for rows.Next() {
		var r AgentAccountRow
		if err := rows.Scan(&r.ID, &r.WorkspaceID, &r.Name, &r.Platform, &r.Handle); err == nil {
			out = append(out, r)
		}
	}
	return out, rows.Err()
}

func (p *Postgres) AddAgentAccount(ctx context.Context, workspaceID, currentID, platform, handle, name string) (AgentAccountRow, string, error) {
	var hp *string
	if handle != "" {
		hp = &handle
	}
	if handle != "" {
		var r AgentAccountRow
		err := p.Pool.QueryRow(ctx, `SELECT id,"workspaceId",name,platform,handle FROM "CreatorAccount" WHERE "workspaceId"=$1 AND platform=$2 AND handle=$3 AND status='active'`, workspaceID, platform, handle).Scan(&r.ID, &r.WorkspaceID, &r.Name, &r.Platform, &r.Handle)
		if err == nil {
			return r, "reused", nil
		}
	}
	if currentID != "" {
		var r AgentAccountRow
		err := p.Pool.QueryRow(ctx, `UPDATE "CreatorAccount" SET platform=$3,handle=$4,name=CASE WHEN $5<>'' THEN $5 ELSE name END,"updatedAt"=now() WHERE id=$1 AND "workspaceId"=$2 AND status='active' AND (handle IS NULL OR handle='') AND (platform='multi' OR platform=$3) RETURNING id,"workspaceId",name,platform,handle`, currentID, workspaceID, platform, hp, name).Scan(&r.ID, &r.WorkspaceID, &r.Name, &r.Platform, &r.Handle)
		if err == nil {
			return r, "upgraded", nil
		}
	}
	row := AgentAccountRow{ID: agentStepID(), WorkspaceID: workspaceID, Name: name, Platform: platform, Handle: hp}
	_, err := p.Pool.Exec(ctx, `INSERT INTO "CreatorAccount" (id,"workspaceId",name,platform,handle,"personaCard","styleFingerprint") VALUES ($1,$2,$3,$4,$5,'{}','{"voice":[],"format":[],"topic":[]}')`, row.ID, workspaceID, name, platform, hp)
	return row, "created", err
}

func (p *Postgres) UpdateAgentAccount(ctx context.Context, workspaceID, id string, name, handle, platform *string) (*AgentAccountRow, error) {
	sets := []string{}
	args := []any{id, workspaceID}
	add := func(col string, v *string) {
		if v != nil {
			args = append(args, *v)
			sets = append(sets, fmt.Sprintf("%s=$%d", col, len(args)))
		}
	}
	add("name", name)
	add("handle", handle)
	add("platform", platform)
	if len(sets) == 0 {
		return p.getAccount(ctx, workspaceID, id)
	}
	var r AgentAccountRow
	err := p.Pool.QueryRow(ctx, `UPDATE "CreatorAccount" SET `+strings.Join(sets, ",")+`,"updatedAt"=now() WHERE id=$1 AND "workspaceId"=$2 AND status='active' RETURNING id,"workspaceId",name,platform,handle`, args...).Scan(&r.ID, &r.WorkspaceID, &r.Name, &r.Platform, &r.Handle)
	if err != nil {
		return nil, nil
	}
	return &r, nil
}

func (p *Postgres) getAccount(ctx context.Context, workspaceID, id string) (*AgentAccountRow, error) {
	var r AgentAccountRow
	err := p.Pool.QueryRow(ctx, `SELECT id,"workspaceId",name,platform,handle FROM "CreatorAccount" WHERE id=$1 AND "workspaceId"=$2`, id, workspaceID).Scan(&r.ID, &r.WorkspaceID, &r.Name, &r.Platform, &r.Handle)
	if err != nil {
		return nil, nil
	}
	return &r, nil
}

func (p *Postgres) SensitiveWordsForCheck(ctx context.Context, tenantID, platform string) ([]SensitiveRow, error) {
	rows, err := p.Pool.Query(ctx, `SELECT word,tier,action,suggestion,platform FROM "SensitiveWord" WHERE enabled=true AND (tier IN ('legal','industry') OR (tier='platform' AND (platform=$2 OR platform IS NULL)) OR (tier='custom' AND "tenantId"=$1))`, tenantID, platform)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []SensitiveRow{}
	for rows.Next() {
		var r SensitiveRow
		if err := rows.Scan(&r.Word, &r.Tier, &r.Action, &r.Suggestion, &r.Platform); err == nil {
			out = append(out, r)
		}
	}
	return out, rows.Err()
}

func (p *Postgres) SearchAgentLibrary(ctx context.Context, workspaceID, accountID, keyword string, limit int) ([]AgentLibraryRow, int, error) {
	kw := "%" + keyword + "%"
	var total int
	_ = p.Pool.QueryRow(ctx, `SELECT count(*) FROM "InspirationItem" WHERE "workspaceId"=$1 AND ("accountId"=$2 OR "accountId" IS NULL) AND ($3='' OR title ILIKE $4 OR COALESCE(note,'') ILIKE $4 OR COALESCE(summary,'') ILIKE $4 OR points ILIKE $4)`, workspaceID, accountID, keyword, kw).Scan(&total)
	rows, err := p.Pool.Query(ctx, `SELECT id,title,"accountId",note,summary,points,source FROM "InspirationItem" WHERE "workspaceId"=$1 AND ("accountId"=$2 OR "accountId" IS NULL) AND ($3='' OR title ILIKE $4 OR COALESCE(note,'') ILIKE $4 OR COALESCE(summary,'') ILIKE $4 OR points ILIKE $4) ORDER BY "createdAt" DESC LIMIT $5`, workspaceID, accountID, keyword, kw, limit)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []AgentLibraryRow{}
	for rows.Next() {
		var r AgentLibraryRow
		if err := rows.Scan(&r.ID, &r.Title, &r.AccountID, &r.Note, &r.Summary, &r.Points, &r.Source); err == nil {
			out = append(out, r)
		}
	}
	return out, total, rows.Err()
}

func (p *Postgres) ListAgentMaterials(ctx context.Context, accountID string) ([]AgentMaterialRow, error) {
	rows, err := p.Pool.Query(ctx, `SELECT id,"accountId",type,content FROM "Material" WHERE "accountId"=$1 ORDER BY "createdAt" DESC`, accountID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AgentMaterialRow{}
	for rows.Next() {
		var r AgentMaterialRow
		if err := rows.Scan(&r.ID, &r.AccountID, &r.Type, &r.Content); err == nil {
			out = append(out, r)
		}
	}
	return out, rows.Err()
}

func (p *Postgres) ListPersonaMemories(ctx context.Context, workspaceID, accountID string) ([]AgentMemoryRow, error) {
	rows, err := p.Pool.Query(ctx, `SELECT id,type,content,confidence FROM "MemoryEntry" WHERE "workspaceId"=$1 AND active=true AND ("accountId"=$2 OR "accountId" IS NULL) ORDER BY confidence DESC,"updatedAt" DESC`, workspaceID, accountID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AgentMemoryRow{}
	for rows.Next() {
		var r AgentMemoryRow
		if err := rows.Scan(&r.ID, &r.Type, &r.Content, &r.Confidence); err == nil {
			out = append(out, r)
		}
	}
	return out, rows.Err()
}

func (p *Postgres) WritePersonaMemory(ctx context.Context, workspaceID, accountID, typ, content string) (string, error) {
	id := agentStepID()
	var ap *string
	if accountID != "" {
		ap = &accountID
	}
	_, err := p.Pool.Exec(ctx, `INSERT INTO "MemoryEntry" (id,"workspaceId","accountId",type,content,confidence,"hitCount",active) VALUES ($1,$2,$3,$4,$5,0.5,1,true)`, id, workspaceID, ap, typ, content)
	return id, err
}

func (p *Postgres) ListAgentTemplates(ctx context.Context, tenantID string) ([]AgentTemplateRow, error) {
	// 已安装口径与 workflows 域 listTemplates 对齐的近似：内置或本租户且 enabled；安装过滤在 PG 侧 join WorkflowInstall（自建模板无安装行视为已装）。
	rows, err := p.Pool.Query(ctx, `SELECT t.id,t.name,t.emoji,COALESCE(t.persona,''),COALESCE(t.requires,''),COALESCE(t.mode,''),COALESCE(t."agentConfig",''),COALESCE(jsonb_array_length(CASE WHEN t.steps LIKE '[%' THEN t.steps::jsonb ELSE '[]'::jsonb END),0) FROM "WorkflowTemplate" t WHERE t.enabled=true AND (t."isBuiltin"=true OR t."tenantId"=$1) AND (t."isBuiltin"=false OR EXISTS (SELECT 1 FROM "WorkflowInstall" i WHERE i."templateId"=t.id AND i."tenantId"=$1 AND i.enabled=true)) ORDER BY t.name ASC`, tenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AgentTemplateRow{}
	for rows.Next() {
		var r AgentTemplateRow
		if err := rows.Scan(&r.ID, &r.Name, &r.Emoji, &r.Persona, &r.Requires, &r.Mode, &r.AgentConfig, &r.Steps); err == nil {
			r.Installed = true
			out = append(out, r)
		}
	}
	return out, rows.Err()
}

func (p *Postgres) GetAgentTemplate(ctx context.Context, tenantID, id string) (*AgentTemplateRow, error) {
	var r AgentTemplateRow
	err := p.Pool.QueryRow(ctx, `SELECT id,name,emoji,COALESCE(persona,''),COALESCE(requires,''),COALESCE(mode,''),COALESCE("agentConfig",''),0 FROM "WorkflowTemplate" WHERE id=$1 AND enabled=true AND ("isBuiltin"=true OR "tenantId"=$2)`, id, tenantID).Scan(&r.ID, &r.Name, &r.Emoji, &r.Persona, &r.Requires, &r.Mode, &r.AgentConfig, &r.Steps)
	if err != nil {
		return nil, nil
	}
	r.Installed = true
	return &r, nil
}

func (p *Postgres) ListAgentSkills(ctx context.Context, tenantID string) ([]AgentSkillRow, error) {
	rows, err := p.Pool.Query(ctx, `SELECT s.id,s.slug,s.name,s.emoji,s.platform,s.description,s."outputKind" FROM "ContentSkill" s WHERE s.enabled=true AND (s."isBuiltin"=true OR s."tenantId"=$1) AND (s."isBuiltin"=false OR EXISTS (SELECT 1 FROM "SkillInstall" i WHERE i."skillId"=s.id AND i."tenantId"=$1 AND i.enabled=true)) ORDER BY s.name ASC`, tenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AgentSkillRow{}
	for rows.Next() {
		var r AgentSkillRow
		if err := rows.Scan(&r.ID, &r.Slug, &r.Name, &r.Emoji, &r.Platform, &r.Description, &r.OutputKind); err == nil {
			out = append(out, r)
		}
	}
	return out, rows.Err()
}

func (p *Postgres) ListAgentSchedules(ctx context.Context, workspaceID string) ([]AgentScheduleRow, error) {
	rows, err := p.Pool.Query(ctx, `SELECT s.id,s."workspaceId",s."accountId",s."targetKind",s.weekdays,s."templateId",s."taskPresetId",COALESCE(t.name,''),s."atHour",s."atMinute",s."failStreak",s.enabled,s."lastStatus",s."lastError" FROM "ScheduledAgent" s LEFT JOIN "WorkflowTemplate" t ON t.id=s."templateId" WHERE s."workspaceId"=$1 ORDER BY s."atHour" ASC,s."atMinute" ASC`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AgentScheduleRow{}
	for rows.Next() {
		var r AgentScheduleRow
		if err := rows.Scan(&r.ID, &r.WorkspaceID, &r.AccountID, &r.TargetKind, &r.Weekdays, &r.TemplateID, &r.TaskPresetID, &r.TemplateName, &r.AtHour, &r.AtMinute, &r.FailStreak, &r.Enabled, &r.LastStatus, &r.LastError); err == nil {
			out = append(out, r)
		}
	}
	return out, rows.Err()
}

func (p *Postgres) CreateAgentSchedule(ctx context.Context, rec AgentScheduleRow, createdBy string) (string, error) {
	var count int
	if err := p.Pool.QueryRow(ctx, `SELECT count(*) FROM "ScheduledAgent" WHERE "workspaceId"=$1`, rec.WorkspaceID).Scan(&count); err != nil {
		return "", err
	}
	if count >= 20 {
		return "", fmt.Errorf("最多配 20 条定时计划（每天总共也只跑这么多次）")
	}
	id := agentStepID()
	_, err := p.Pool.Exec(ctx, `INSERT INTO "ScheduledAgent" (id,"workspaceId","targetKind","taskPresetId","accountId","templateId","atHour","atMinute",weekdays,"createdBy") VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`, id, rec.WorkspaceID, rec.TargetKind, rec.TaskPresetID, rec.AccountID, rec.TemplateID, rec.AtHour, rec.AtMinute, rec.Weekdays, createdBy)
	return id, err
}

func (p *Postgres) ListAgentBrowserTasks(ctx context.Context, workspaceID string, limit int) ([]AgentBrowserTaskRow, error) {
	rows, err := p.Pool.Query(ctx, `SELECT id,kind,status,result,error,"createdAt" FROM "BrowserTask" WHERE "workspaceId"=$1 ORDER BY "createdAt" DESC LIMIT $2`, workspaceID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AgentBrowserTaskRow{}
	for rows.Next() {
		var r AgentBrowserTaskRow
		if err := rows.Scan(&r.ID, &r.Kind, &r.Status, &r.Result, &r.Error, &r.CreatedAt); err == nil {
			out = append(out, r)
		}
	}
	return out, rows.Err()
}

func (p *Postgres) ListPublishPlans(ctx context.Context, workspaceID, accountID, status string, limit int) ([]AgentPublishPlanRow, error) {
	rows, err := p.Pool.Query(ctx, `SELECT pl.id,pl."draftId",COALESCE(d.title,''),pl."createdAt" FROM "PublishPlan" pl LEFT JOIN "Draft" d ON d.id=pl."draftId" WHERE pl."workspaceId"=$1 AND pl."accountId"=$2 AND pl.status=$3 ORDER BY pl."createdAt" DESC LIMIT $4`, workspaceID, accountID, status, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AgentPublishPlanRow{}
	for rows.Next() {
		var r AgentPublishPlanRow
		if err := rows.Scan(&r.ID, &r.DraftID, &r.DraftTitle, &r.CreatedAt); err == nil {
			tasks, _ := p.Pool.Query(ctx, `SELECT platform,status,"publishedUrl",error FROM "PublishTask" WHERE "planId"=$1 ORDER BY "createdAt" ASC`, r.ID)
			if tasks != nil {
				for tasks.Next() {
					var t AgentPublishTaskRow
					if err := tasks.Scan(&t.Platform, &t.Status, &t.PublishedURL, &t.Error); err == nil {
						r.Tasks = append(r.Tasks, t)
					}
				}
				tasks.Close()
			}
			out = append(out, r)
		}
	}
	return out, rows.Err()
}

func (p *Postgres) CreatePublishPlan(ctx context.Context, workspaceID, accountID, draftID, memberID string, tasks []PublishTaskSeed) (string, error) {
	draft, err := p.GetAgentDraft(ctx, workspaceID, draftID)
	if err != nil || draft == nil {
		return "", fmt.Errorf("草稿不存在")
	}
	if strings.TrimSpace(draft.Content) == "" {
		return "", fmt.Errorf("这篇稿子还没有正文")
	}
	id := agentStepID()
	tx, err := p.Pool.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `INSERT INTO "PublishPlan" (id,"workspaceId","accountId","draftId",status,"aigcConfirmed","createdBy") VALUES ($1,$2,$3,$4,'open',true,$5)`, id, workspaceID, accountID, draftID, memberID); err != nil {
		return "", err
	}
	for _, t := range tasks {
		if _, err := tx.Exec(ctx, `INSERT INTO "PublishTask" (id,"planId",platform,channel,status,title,content,extra) VALUES ($1,$2,$3,$4,'ready',$5,$6,'{"usedBaseDraft":false}')`, agentStepID(), id, t.Platform, t.Channel, t.Title, t.Content); err != nil {
			return "", err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return "", err
	}
	return id, nil
}

func (p *Postgres) LedgerList(ctx context.Context, workspaceID, botSlug string) ([]AgentLedgerRow, error) {
	rows, err := p.Pool.Query(ctx, `SELECT key,value,"updatedAt" FROM "AgentLedger" WHERE "workspaceId"=$1 AND "botSlug"=$2 AND kind='kv' ORDER BY "updatedAt" DESC LIMIT 30`, workspaceID, botSlug)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AgentLedgerRow{}
	for rows.Next() {
		var r AgentLedgerRow
		if err := rows.Scan(&r.Key, &r.Value, &r.UpdatedAt); err == nil {
			out = append(out, r)
		}
	}
	return out, rows.Err()
}

func (p *Postgres) LedgerSetKV(ctx context.Context, workspaceID, botSlug, key, value string) (bool, error) {
	k := strings.TrimSpace(key)
	if r := []rune(k); len(r) > 40 {
		k = string(r[:40])
	}
	if k == "" {
		return false, fmt.Errorf("键不能为空")
	}
	v := strings.TrimSpace(value)
	if r := []rune(v); len(r) > 4000 {
		v = string(r[:4000])
	}
	if v == "" {
		_, err := p.Pool.Exec(ctx, `DELETE FROM "AgentLedger" WHERE "workspaceId"=$1 AND "botSlug"=$2 AND kind='kv' AND key=$3`, workspaceID, botSlug, k)
		return true, err
	}
	var exists bool
	_ = p.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM "AgentLedger" WHERE "workspaceId"=$1 AND "botSlug"=$2 AND kind='kv' AND key=$3)`, workspaceID, botSlug, k).Scan(&exists)
	if !exists {
		var n int
		_ = p.Pool.QueryRow(ctx, `SELECT count(*) FROM "AgentLedger" WHERE "workspaceId"=$1 AND "botSlug"=$2 AND kind='kv'`, workspaceID, botSlug).Scan(&n)
		if n >= 30 {
			return false, fmt.Errorf("台账最多 30 条，先把不用的写空删掉")
		}
	}
	_, err := p.Pool.Exec(ctx, `INSERT INTO "AgentLedger" (id,"workspaceId","botSlug",kind,key,value) VALUES ($1,$2,$3,'kv',$4,$5) ON CONFLICT ("workspaceId","botSlug",kind,key) DO UPDATE SET value=EXCLUDED.value,"updatedAt"=now()`, agentStepID(), workspaceID, botSlug, k, v)
	return false, err
}

func (p *Postgres) MarkSeen(ctx context.Context, workspaceID, botSlug string, ids []string, note string) ([]string, []string, error) {
	uniq := []string{}
	set := map[string]bool{}
	for _, id := range ids {
		s := strings.TrimSpace(id)
		if r := []rune(s); len(r) > 500 {
			s = string(r[:500])
		}
		if s == "" || set[s] {
			continue
		}
		set[s] = true
		uniq = append(uniq, s)
	}
	if len(uniq) > 200 {
		uniq = uniq[:200]
	}
	had := map[string]bool{}
	rows, err := p.Pool.Query(ctx, `SELECT key FROM "AgentLedger" WHERE "workspaceId"=$1 AND "botSlug"=$2 AND kind='seen' AND key=ANY($3)`, workspaceID, botSlug, uniq)
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var k string
			if rows.Scan(&k) == nil {
				had[k] = true
			}
		}
	}
	fresh, seen := []string{}, []string{}
	for _, k := range uniq {
		if had[k] {
			seen = append(seen, k)
		} else {
			fresh = append(fresh, k)
		}
	}
	v := strings.TrimSpace(note)
	if r := []rune(v); len(r) > 200 {
		v = string(r[:200])
	}
	for _, k := range fresh {
		_, _ = p.Pool.Exec(ctx, `INSERT INTO "AgentLedger" (id,"workspaceId","botSlug",kind,key,value) VALUES ($1,$2,$3,'seen',$4,$5) ON CONFLICT DO NOTHING`, agentStepID(), workspaceID, botSlug, k, v)
	}
	return fresh, seen, nil
}

func (p *Postgres) ListAgentRecipes(ctx context.Context, workspaceID string) ([]AgentRecipeRow, error) {
	rows, err := p.Pool.Query(ctx, `SELECT id,name,origin,status FROM "ScrapeRecipe" WHERE "workspaceId"=$1 ORDER BY "createdAt" DESC`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AgentRecipeRow{}
	for rows.Next() {
		var r AgentRecipeRow
		if err := rows.Scan(&r.ID, &r.Name, &r.Origin, &r.Status); err == nil {
			out = append(out, r)
		}
	}
	return out, rows.Err()
}

func (p *Postgres) ListAgentAiTools(ctx context.Context, workspaceID string) ([]AgentAiToolRow, error) {
	rows, err := p.Pool.Query(ctx, `SELECT id,name,label,status,uses,"usedCount","lastError" FROM "AgentToolDef" WHERE "workspaceId"=$1 ORDER BY "createdAt" DESC`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AgentAiToolRow{}
	for rows.Next() {
		var r AgentAiToolRow
		if err := rows.Scan(&r.ID, &r.Name, &r.Label, &r.Status, &r.Uses, &r.UsedCount, &r.LastError); err == nil {
			out = append(out, r)
		}
	}
	return out, rows.Err()
}

func (p *Postgres) CreateAgentAiTool(ctx context.Context, draft AgentAiToolDraft) (string, error) {
	id := agentStepID()
	_, err := p.Pool.Exec(ctx, `INSERT INTO "AgentToolDef" (id,"tenantId","workspaceId",name,label,description,params,uses,code,status,write,costly,contract,"authoredByRunId","createdBy") VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,'draft',$10,$11,$12,$13,$14)`,
		id, draft.TenantID, draft.WorkspaceID, draft.Name, draft.Label, draft.Description, draft.Params, draft.Uses, draft.Code, draft.Write, draft.Costly, draft.Contract, nullStr(draft.AuthoredByRunID), draft.CreatedBy)
	if err != nil {
		return "", fmt.Errorf("这个工作区已经有一个叫「%s」的自写工具了", draft.Name)
	}
	return id, nil
}

func nullStr(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

var _ = time.Now
