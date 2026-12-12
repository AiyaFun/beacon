package store

// compliance 域读面与写面（轮10）：对位 TS compliance/page.tsx + actions.ts。
// 检测口径同 lib/compliance/engine.ts checkText（启用词 ∩ 分级范围、子串扫描、
// block>warn>pass）；语义复检（LLM）未迁，API 如实标 semantic=null。
// 词库写入后 TS 需 invalidateDfaCache——Go 侧每次现查现扫，无缓存即无失效问题。

import (
	"context"
	"sort"
	"time"
)

type ComplianceWordRow struct {
	ID, Word, Tier, Action string
	TenantID, Platform     *string
	Suggestion, Category   *string
	Enabled                bool
	CreatedAt              time.Time
}

type ComplianceFeedbackRow struct {
	ID, TenantID, Word, Tier, Context, Reason, Status string
	ResolvedAt                                        *time.Time
	CreatedAt                                         time.Time
}

type ComplianceStore interface {
	ComplianceWordsVisible(ctx context.Context, tenantID string) ([]ComplianceWordRow, error)
	ComplianceWordsForCheck(ctx context.Context, tenantID, platform string) ([]ComplianceWordRow, error)
	ComplianceWordAdd(ctx context.Context, tenantID, word, action string, platform, suggestion *string) (string, error)
	ComplianceWordRemove(ctx context.Context, tenantID, id string) (bool, error)
	ComplianceWordToggle(ctx context.Context, tenantID, id string) (bool, bool, error)
	ComplianceFeedbackList(ctx context.Context, tenantID string, take int) ([]ComplianceFeedbackRow, error)
	ComplianceFeedbackSubmit(ctx context.Context, tenantID, word, tier, context, reason string) (string, error)
	ComplianceFeedbackResolve(ctx context.Context, tenantID, id, verdict string) (bool, error)
	ComplianceCheckCreate(ctx context.Context, draftID, platform, hitsJSON, riskLevel string) error
	DraftOwnedBy(ctx context.Context, accountID, draftID string) (bool, error)
	WorkspaceDraftOptions(ctx context.Context, workspaceID string, take int) ([]DraftOption, error)
}

type DraftOption struct {
	ID, Title, Content string
}

const complianceWordCols = `id,"tenantId",word,tier,COALESCE(platform,''),action,suggestion,category,enabled,"createdAt"`

func scanComplianceWord(rows interface{ Scan(...any) error }) (ComplianceWordRow, error) {
	var r ComplianceWordRow
	var platform string
	err := rows.Scan(&r.ID, &r.TenantID, &r.Word, &r.Tier, &platform, &r.Action, &r.Suggestion, &r.Category, &r.Enabled, &r.CreatedAt)
	if platform != "" {
		r.Platform = &platform
	}
	return r, err
}

func (p *Postgres) ComplianceWordsVisible(ctx context.Context, tenantID string) ([]ComplianceWordRow, error) {
	rows, err := p.Pool.Query(ctx, `SELECT `+complianceWordCols+` FROM "SensitiveWord" WHERE (("tenantId" IS NULL AND enabled=true) OR "tenantId"=$1) ORDER BY "createdAt" ASC`, tenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ComplianceWordRow
	for rows.Next() {
		r, err := scanComplianceWord(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (p *Postgres) ComplianceWordsForCheck(ctx context.Context, tenantID, platform string) ([]ComplianceWordRow, error) {
	rows, err := p.Pool.Query(ctx, `SELECT `+complianceWordCols+` FROM "SensitiveWord" WHERE enabled=true AND (tier='legal' OR (tier='platform' AND platform=$2) OR tier='industry' OR (tier='custom' AND "tenantId"=$1))`, tenantID, platform)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ComplianceWordRow
	for rows.Next() {
		r, err := scanComplianceWord(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (p *Postgres) ComplianceWordAdd(ctx context.Context, tenantID, word, action string, platform, suggestion *string) (string, error) {
	id := newCUIDish()
	_, err := p.Pool.Exec(ctx, `INSERT INTO "SensitiveWord"(id,"tenantId",word,tier,platform,action,suggestion,enabled) VALUES($1,$2,$3,'custom',$4,$5,$6,true)`, id, tenantID, word, platform, action, suggestion)
	return id, err
}

func (p *Postgres) ComplianceWordRemove(ctx context.Context, tenantID, id string) (bool, error) {
	tag, err := p.Pool.Exec(ctx, `DELETE FROM "SensitiveWord" WHERE id=$1 AND "tenantId"=$2 AND tier='custom'`, id, tenantID)
	return tag.RowsAffected() > 0, err
}

func (p *Postgres) ComplianceWordToggle(ctx context.Context, tenantID, id string) (bool, bool, error) {
	var enabled bool
	err := p.Pool.QueryRow(ctx, `UPDATE "SensitiveWord" SET enabled=NOT enabled WHERE id=$1 AND "tenantId"=$2 AND tier='custom' RETURNING enabled`, id, tenantID).Scan(&enabled)
	if err != nil {
		return false, false, nil
	}
	return true, enabled, nil
}

func (p *Postgres) ComplianceFeedbackList(ctx context.Context, tenantID string, take int) ([]ComplianceFeedbackRow, error) {
	rows, err := p.Pool.Query(ctx, `SELECT id,"tenantId",word,tier,context,reason,status,"resolvedAt","createdAt" FROM "ComplianceFeedback" WHERE "tenantId"=$1 ORDER BY "createdAt" DESC LIMIT $2`, tenantID, take)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ComplianceFeedbackRow
	for rows.Next() {
		var r ComplianceFeedbackRow
		if err := rows.Scan(&r.ID, &r.TenantID, &r.Word, &r.Tier, &r.Context, &r.Reason, &r.Status, &r.ResolvedAt, &r.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (p *Postgres) ComplianceFeedbackSubmit(ctx context.Context, tenantID, word, tier, context, reason string) (string, error) {
	id := newCUIDish()
	_, err := p.Pool.Exec(ctx, `INSERT INTO "ComplianceFeedback"(id,"tenantId",word,tier,context,reason,status) VALUES($1,$2,$3,$4,$5,$6,'pending')`, id, tenantID, word, tier, context, reason)
	return id, err
}

func (p *Postgres) ComplianceFeedbackResolve(ctx context.Context, tenantID, id, verdict string) (bool, error) {
	tag, err := p.Pool.Exec(ctx, `UPDATE "ComplianceFeedback" SET status=$3,"resolvedAt"=now() WHERE id=$1 AND "tenantId"=$2`, id, tenantID, verdict)
	return tag.RowsAffected() > 0, err
}

func (p *Postgres) ComplianceCheckCreate(ctx context.Context, draftID, platform, hitsJSON, riskLevel string) error {
	_, err := p.Pool.Exec(ctx, `INSERT INTO "ComplianceCheck"(id,"draftId",platform,hits,"riskLevel") VALUES($1,$2,$3,$4,$5)`, newCUIDish(), draftID, platform, hitsJSON, riskLevel)
	return err
}

func (p *Postgres) DraftOwnedBy(ctx context.Context, accountID, draftID string) (bool, error) {
	var n int
	err := p.Pool.QueryRow(ctx, `SELECT count(*) FROM "Draft" WHERE id=$1 AND "accountId"=$2`, draftID, accountID).Scan(&n)
	return n > 0, err
}

func (p *Postgres) WorkspaceDraftOptions(ctx context.Context, workspaceID string, take int) ([]DraftOption, error) {
	rows, err := p.Pool.Query(ctx, `SELECT d.id,d.title,COALESCE((SELECT v.content FROM "DraftVersion" v WHERE v."draftId"=d.id ORDER BY v.seq DESC LIMIT 1),'') FROM "Draft" d JOIN "CreatorAccount" a ON a.id=d."accountId" WHERE a."workspaceId"=$1 ORDER BY d."updatedAt" DESC LIMIT $2`, workspaceID, take)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []DraftOption
	for rows.Next() {
		var r DraftOption
		if err := rows.Scan(&r.ID, &r.Title, &r.Content); err != nil {
			return nil, err
		}
		if r.Content == "" {
			r.Content = r.Title
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// ── Memory ──

func (m *Memory) ComplianceWordsVisible(_ context.Context, tenantID string) ([]ComplianceWordRow, error) {
	var out []ComplianceWordRow
	for _, wd := range m.ComplianceWords {
		if wd.TenantID == nil && wd.Enabled {
			out = append(out, wd)
		} else if wd.TenantID != nil && *wd.TenantID == tenantID {
			out = append(out, wd)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].CreatedAt.Before(out[j].CreatedAt) })
	return out, nil
}

func (m *Memory) ComplianceWordsForCheck(_ context.Context, tenantID, platform string) ([]ComplianceWordRow, error) {
	var out []ComplianceWordRow
	for _, wd := range m.ComplianceWords {
		if !wd.Enabled {
			continue
		}
		switch wd.Tier {
		case "legal", "industry":
			out = append(out, wd)
		case "platform":
			if wd.Platform != nil && *wd.Platform == platform {
				out = append(out, wd)
			}
		case "custom":
			if wd.TenantID != nil && *wd.TenantID == tenantID {
				out = append(out, wd)
			}
		}
	}
	return out, nil
}

func (m *Memory) ComplianceWordAdd(_ context.Context, tenantID, word, action string, platform, suggestion *string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	id := "cw" + time.Now().Format("150405.000000")
	m.ComplianceWords = append(m.ComplianceWords, ComplianceWordRow{ID: id, TenantID: &tenantID, Word: word, Tier: "custom", Action: action, Platform: platform, Suggestion: suggestion, Enabled: true, CreatedAt: time.Now()})
	return id, nil
}

func (m *Memory) ComplianceWordRemove(_ context.Context, tenantID, id string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, wd := range m.ComplianceWords {
		if wd.ID == id && wd.TenantID != nil && *wd.TenantID == tenantID && wd.Tier == "custom" {
			m.ComplianceWords = append(m.ComplianceWords[:i], m.ComplianceWords[i+1:]...)
			return true, nil
		}
	}
	return false, nil
}

func (m *Memory) ComplianceWordToggle(_ context.Context, tenantID, id string) (bool, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, wd := range m.ComplianceWords {
		if wd.ID == id && wd.TenantID != nil && *wd.TenantID == tenantID && wd.Tier == "custom" {
			m.ComplianceWords[i].Enabled = !wd.Enabled
			return true, m.ComplianceWords[i].Enabled, nil
		}
	}
	return false, false, nil
}

func (m *Memory) ComplianceFeedbackList(_ context.Context, tenantID string, take int) ([]ComplianceFeedbackRow, error) {
	var out []ComplianceFeedbackRow
	for _, f := range m.ComplianceFeedback {
		if f.TenantID == tenantID {
			out = append(out, f)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	if len(out) > take {
		out = out[:take]
	}
	return out, nil
}

func (m *Memory) ComplianceFeedbackSubmit(_ context.Context, tenantID, word, tier, context, reason string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	id := "cf" + time.Now().Format("150405.000000")
	m.ComplianceFeedback = append(m.ComplianceFeedback, ComplianceFeedbackRow{ID: id, TenantID: tenantID, Word: word, Tier: tier, Context: context, Reason: reason, Status: "pending", CreatedAt: time.Now()})
	return id, nil
}

func (m *Memory) ComplianceFeedbackResolve(_ context.Context, tenantID, id, verdict string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, f := range m.ComplianceFeedback {
		if f.ID == id && f.TenantID == tenantID {
			now := time.Now()
			m.ComplianceFeedback[i].Status = verdict
			m.ComplianceFeedback[i].ResolvedAt = &now
			return true, nil
		}
	}
	return false, nil
}

func (m *Memory) ComplianceCheckCreate(_ context.Context, draftID, platform, hitsJSON, riskLevel string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ComplianceChecks = append(m.ComplianceChecks, struct {
		DraftID, Platform, Hits, RiskLevel string
	}{draftID, platform, hitsJSON, riskLevel})
	return nil
}

func (m *Memory) DraftOwnedBy(_ context.Context, accountID, draftID string) (bool, error) {
	for _, d := range m.Drafts {
		if d.ID == draftID && d.AccountID == accountID {
			return true, nil
		}
	}
	return false, nil
}

func (m *Memory) WorkspaceDraftOptions(_ context.Context, workspaceID string, take int) ([]DraftOption, error) {
	accIDs := map[string]bool{}
	for _, acc := range m.Accounts[workspaceID] {
		accIDs[acc.ID] = true
	}
	var ds []DraftRec
	for _, d := range m.Drafts {
		if accIDs[d.AccountID] {
			ds = append(ds, d)
		}
	}
	// Memory DraftRec 无 UpdatedAt（种子范围），保持种子顺序即近似最近序。
	var out []DraftOption
	for _, d := range ds {
		content := d.Title
		if vs := m.Versions[d.ID]; len(vs) > 0 {
			content = vs[len(vs)-1].Content
		}
		out = append(out, DraftOption{ID: d.ID, Title: d.Title, Content: content})
		if len(out) >= take {
			break
		}
	}
	return out, nil
}
