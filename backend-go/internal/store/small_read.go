package store

// battle/runs/workflows 三小域读面补充（轮8）：
// battle 对位 lib/battle/report.ts 的取数；workflows 对位 workflows/page.tsx 的列表取数。
// runs 复用 AgentRunStore，不在此重复。

import (
	"context"
	"sort"
	"time"
)

type BattleWatchRow struct {
	CompetitorID, Name, Platform string
}

type BattlePostRow struct {
	ID                            string
	CompetitorID, Platform, Title string
	URL                           *string
	Metrics                       string
	PublishedAt                   *time.Time
}

type SmallReadStore interface {
	BattleWatch(ctx context.Context, workspaceID string) ([]BattleWatchRow, error)
	BattleRivalPosts(ctx context.Context, competitorIDs []string, since time.Time, take int) ([]BattlePostRow, error)
	WfListTemplates(ctx context.Context, tenantID string) ([]WfTemplateRec, error)
	WfInstalledIDs(ctx context.Context, tenantID string) (map[string]bool, error)
	WfListPresets(ctx context.Context, workspaceID string) ([]PresetRec, error)
	WfListSchedules(ctx context.Context, workspaceID string) ([]ScheduleRec, error)
	WfListRuns(ctx context.Context, workspaceID string, take int) ([]WorkflowRunRow, error)
	WfListKnowledge(ctx context.Context, workspaceID string) ([]KnowledgeRec, error)
}

// ── PG ──

func (p *Postgres) BattleWatch(ctx context.Context, workspaceID string) ([]BattleWatchRow, error) {
	rows, err := p.Pool.Query(ctx, `SELECT c.id,c.name,c.platform FROM "WatchlistItem" w JOIN "CompetitorAccount" c ON c.id=w."competitorId" WHERE w."workspaceId"=$1 ORDER BY w."addedAt" ASC`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []BattleWatchRow
	for rows.Next() {
		var r BattleWatchRow
		if err := rows.Scan(&r.CompetitorID, &r.Name, &r.Platform); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (p *Postgres) BattleRivalPosts(ctx context.Context, competitorIDs []string, since time.Time, take int) ([]BattlePostRow, error) {
	if len(competitorIDs) == 0 {
		return nil, nil
	}
	rows, err := p.Pool.Query(ctx, `SELECT "competitorId",platform,title,url,"publishedAt",metrics::text FROM "CrawledPost" WHERE "competitorId"=ANY($1::text[]) AND "publishedAt">=$2 ORDER BY "publishedAt" DESC LIMIT $3`, competitorIDs, since, take)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []BattlePostRow
	for rows.Next() {
		var r BattlePostRow
		if err := rows.Scan(&r.CompetitorID, &r.Platform, &r.Title, &r.URL, &r.PublishedAt, &r.Metrics); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (p *Postgres) WfListTemplates(ctx context.Context, tenantID string) ([]WfTemplateRec, error) {
	rows, err := p.Pool.Query(ctx, `SELECT `+wfCols+` FROM "WorkflowTemplate" WHERE "isBuiltin"=true OR "tenantId"=$1 ORDER BY "isBuiltin" DESC, name ASC`, tenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []WfTemplateRec
	for rows.Next() {
		var t WfTemplateRec
		if err := rows.Scan(&t.ID, &t.TenantID, &t.Slug, &t.Name, &t.Description, &t.Emoji, &t.Category, &t.Persona, &t.Requires, &t.Steps, &t.Mode, &t.AgentConfig, &t.IsBuiltin, &t.Enabled, &t.CreatedBy); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (p *Postgres) WfInstalledIDs(ctx context.Context, tenantID string) (map[string]bool, error) {
	rows, err := p.Pool.Query(ctx, `SELECT "templateId" FROM "WorkflowInstall" WHERE "tenantId"=$1 AND enabled=true`, tenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out[id] = true
	}
	return out, rows.Err()
}

func (p *Postgres) WfListPresets(ctx context.Context, workspaceID string) ([]PresetRec, error) {
	rows, err := p.Pool.Query(ctx, `SELECT `+presetCols+` FROM "TaskPreset" WHERE "workspaceId"=$1 ORDER BY title ASC`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []PresetRec
	for rows.Next() {
		var r PresetRec
		if err := rows.Scan(&r.ID, &r.TenantID, &r.WorkspaceID, &r.Title, &r.Goal, &r.AgentTemplateID, &r.AuthMode, &r.PreauthorizedTools, &r.ProviderID, &r.Enabled, &r.CreatedBy); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (p *Postgres) WfListSchedules(ctx context.Context, workspaceID string) ([]ScheduleRec, error) {
	rows, err := p.Pool.Query(ctx, `SELECT `+schedCols+` FROM "ScheduledAgent" WHERE "workspaceId"=$1 ORDER BY "atHour","atMinute" ASC`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ScheduleRec
	for rows.Next() {
		var r ScheduleRec
		if err := rows.Scan(&r.ID, &r.WorkspaceID, &r.AccountID, &r.TargetKind, &r.TaskPresetID, &r.TemplateID, &r.AtHour, &r.AtMinute, &r.Weekdays, &r.ProviderID, &r.Enabled, &r.FailStreak, &r.LastRunDay, &r.LastStatus, &r.LastError, &r.CreatedBy); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (p *Postgres) WfListRuns(ctx context.Context, workspaceID string, take int) ([]WorkflowRunRow, error) {
	rows, err := p.Pool.Query(ctx, `SELECT id,"workspaceId",status,"accountId","templateId","draftId","stepIndex",log,error,"updatedAt" FROM "WorkflowRun" WHERE "workspaceId"=$1 ORDER BY "updatedAt" DESC LIMIT $2`, workspaceID, take)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []WorkflowRunRow
	for rows.Next() {
		var r WorkflowRunRow
		if err := rows.Scan(&r.ID, &r.WorkspaceID, &r.Status, &r.AccountID, &r.TemplateID, &r.DraftID, &r.StepIndex, &r.Log, &r.Error, &r.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (p *Postgres) WfListKnowledge(ctx context.Context, workspaceID string) ([]KnowledgeRec, error) {
	rows, err := p.Pool.Query(ctx, `SELECT id,"workspaceId","templateId","sourceType","sourceId",purpose,priority,enabled,"createdBy" FROM "AgentKnowledgeBinding" WHERE "workspaceId"=$1 ORDER BY priority DESC`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []KnowledgeRec
	for rows.Next() {
		var r KnowledgeRec
		if err := rows.Scan(&r.ID, &r.WorkspaceID, &r.TemplateID, &r.SourceType, &r.SourceID, &r.Purpose, &r.Priority, &r.Enabled, &r.CreatedBy); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// ── Memory ──

func (m *Memory) BattleWatch(_ context.Context, workspaceID string) ([]BattleWatchRow, error) {
	if m.AgentData == nil {
		return nil, nil
	}
	var out []BattleWatchRow
	for _, w := range m.AgentData.Watch {
		if w.WorkspaceID == workspaceID {
			out = append(out, BattleWatchRow{CompetitorID: w.CompetitorID, Name: w.Name, Platform: w.Platform})
		}
	}
	return out, nil
}

func (m *Memory) BattleRivalPosts(_ context.Context, competitorIDs []string, since time.Time, take int) ([]BattlePostRow, error) {
	want := map[string]bool{}
	for _, id := range competitorIDs {
		want[id] = true
	}
	var out []BattlePostRow
	for _, p := range m.BattlePosts {
		if want[p.CompetitorID] && p.PublishedAt != nil && !p.PublishedAt.Before(since) {
			out = append(out, p)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].PublishedAt.After(*out[j].PublishedAt) })
	if len(out) > take {
		out = out[:take]
	}
	return out, nil
}

func (m *Memory) WfListTemplates(_ context.Context, tenantID string) ([]WfTemplateRec, error) {
	var out []WfTemplateRec
	for _, t := range m.WfTemplates {
		if t.IsBuiltin || (t.TenantID != nil && *t.TenantID == tenantID) {
			out = append(out, t)
		}
	}
	return out, nil
}

func (m *Memory) WfInstalledIDs(_ context.Context, tenantID string) (map[string]bool, error) {
	out := map[string]bool{}
	for k, v := range m.WfInstalls {
		if v && len(k) > len(tenantID) && k[:len(tenantID)] == tenantID {
			out[k[len(tenantID)+1:]] = true
		}
	}
	return out, nil
}

func (m *Memory) WfListPresets(_ context.Context, workspaceID string) ([]PresetRec, error) {
	var out []PresetRec
	for _, r := range m.Presets {
		if r.WorkspaceID == workspaceID {
			out = append(out, r)
		}
	}
	return out, nil
}

func (m *Memory) WfListSchedules(_ context.Context, workspaceID string) ([]ScheduleRec, error) {
	var out []ScheduleRec
	for _, r := range m.Schedules {
		if r.WorkspaceID == workspaceID {
			out = append(out, r)
		}
	}
	return out, nil
}

func (m *Memory) WfListRuns(_ context.Context, workspaceID string, take int) ([]WorkflowRunRow, error) {
	var out []WorkflowRunRow
	for _, r := range m.WorkflowRuns {
		if r.WorkspaceID == workspaceID {
			out = append(out, r)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].UpdatedAt.After(out[j].UpdatedAt) })
	if len(out) > take {
		out = out[:take]
	}
	return out, nil
}

func (m *Memory) WfListKnowledge(_ context.Context, workspaceID string) ([]KnowledgeRec, error) {
	var out []KnowledgeRec
	for _, r := range m.Knowledge {
		if r.WorkspaceID == workspaceID {
			out = append(out, r)
		}
	}
	return out, nil
}
