package store

// studio 域读面（轮8）：草稿列表轻字段（正文不进列表）、选中稿近 10 版、稿件家族、
// 素材候选、已装技能、风格预设。对位 TS studio/page.tsx 的 select 口径。

import (
	"context"
	"encoding/json"
	"time"
)

type DraftLite struct {
	ID, Title, Status, Platform string
	TopicID, ParentDraftID      *string
	CoverAssetID                *string
	UpdatedAt                   time.Time
	VersionCount                int
	LatestSeq                   int
	LatestAuthor                string
	LatestAt                    *time.Time
}

type FamilyMember struct {
	DraftID       string     `json:"draftId"`
	Platform      string     `json:"platform"`
	Title         string     `json:"title"`
	Status        string     `json:"status"`
	ParentDraftID *string    `json:"parentDraftId"`
	PublishedAt   *time.Time `json:"publishedAt"`
	Views         float64    `json:"views"`
}

type MaterialLite struct {
	ID, Type, Content string
}

type StudioReadStore interface {
	DraftsListLite(ctx context.Context, accountID string) ([]DraftLite, error)
	VersionsRecent(ctx context.Context, draftID string, take int) ([]VersionRec, error)
	DraftFamilyOf(ctx context.Context, accountID, draftID string) ([]FamilyMember, error)
	MaterialsLite(ctx context.Context, accountID string, take int) ([]MaterialLite, error)
	InstalledSkillsLite(ctx context.Context, tenantID string) ([]ContentSkillRec, error)
	CoverStylePresets(ctx context.Context, ws string, take int) ([]map[string]any, error)
	AdvisorCounts(ctx context.Context, accountID, draftID string) (sessions int, adopted int, err error)
}

func (p *Postgres) DraftsListLite(ctx context.Context, accountID string) ([]DraftLite, error) {
	rows, err := p.Pool.Query(ctx, `SELECT d.id,d.title,d.status,d.platform,d."topicId",d."parentDraftId",d."coverAssetId",d."updatedAt",
		(SELECT count(*) FROM "DraftVersion" v WHERE v."draftId"=d.id),
		COALESCE((SELECT v.seq FROM "DraftVersion" v WHERE v."draftId"=d.id ORDER BY v.seq DESC LIMIT 1),0),
		COALESCE((SELECT v."authorType" FROM "DraftVersion" v WHERE v."draftId"=d.id ORDER BY v.seq DESC LIMIT 1),''),
		(SELECT v."createdAt" FROM "DraftVersion" v WHERE v."draftId"=d.id ORDER BY v.seq DESC LIMIT 1)
		FROM "Draft" d WHERE d."accountId"=$1 ORDER BY d."updatedAt" DESC`, accountID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []DraftLite
	for rows.Next() {
		var d DraftLite
		if err := rows.Scan(&d.ID, &d.Title, &d.Status, &d.Platform, &d.TopicID, &d.ParentDraftID, &d.CoverAssetID, &d.UpdatedAt, &d.VersionCount, &d.LatestSeq, &d.LatestAuthor, &d.LatestAt); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

func (p *Postgres) VersionsRecent(ctx context.Context, draftID string, take int) ([]VersionRec, error) {
	rows, err := p.Pool.Query(ctx, `SELECT seq,"authorType",content,COALESCE("diffFromPrev",'') FROM "DraftVersion" WHERE "draftId"=$1 ORDER BY seq DESC LIMIT $2`, draftID, take)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []VersionRec
	for rows.Next() {
		var v VersionRec
		if err := rows.Scan(&v.Seq, &v.AuthorType, &v.Content, &v.Diff); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (p *Postgres) DraftFamilyOf(ctx context.Context, accountID, draftID string) ([]FamilyMember, error) {
	// 沿 parentDraftId 上溯到根（防环上限 10）
	root := draftID
	for i := 0; i < 10; i++ {
		var parent *string
		err := p.Pool.QueryRow(ctx, `SELECT "parentDraftId" FROM "Draft" WHERE id=$1 AND "accountId"=$2`, root, accountID).Scan(&parent)
		if err != nil || parent == nil || *parent == "" {
			break
		}
		root = *parent
	}
	rows, err := p.Pool.Query(ctx, `SELECT id,platform,title,status,"parentDraftId","createdAt" FROM "Draft" WHERE "accountId"=$1 AND (id=$2 OR "parentDraftId"=$2) ORDER BY "createdAt" ASC`, accountID, root)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []FamilyMember
	for rows.Next() {
		var f FamilyMember
		var created time.Time
		if err := rows.Scan(&f.DraftID, &f.Platform, &f.Title, &f.Status, &f.ParentDraftID, &created); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range out {
		var metrics string
		var published *time.Time
		err := p.Pool.QueryRow(ctx, `SELECT metrics,"publishedAt" FROM "PublishRecord" WHERE "accountId"=$1 AND "draftId"=$2 ORDER BY "publishedAt" DESC NULLS LAST LIMIT 1`, accountID, out[i].DraftID).Scan(&metrics, &published)
		if err == nil {
			out[i].PublishedAt = published
			out[i].Views = metricsViews(metrics)
		}
	}
	return out, nil
}

func (p *Postgres) MaterialsLite(ctx context.Context, accountID string, take int) ([]MaterialLite, error) {
	rows, err := p.Pool.Query(ctx, `SELECT id,type,content FROM "Material" WHERE "accountId"=$1 AND type IN ('experience','case','opinion') ORDER BY "updatedAt" DESC LIMIT $2`, accountID, take)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []MaterialLite
	for rows.Next() {
		var m MaterialLite
		if err := rows.Scan(&m.ID, &m.Type, &m.Content); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (p *Postgres) InstalledSkillsLite(ctx context.Context, tenantID string) ([]ContentSkillRec, error) {
	rows, err := p.Pool.Query(ctx, `SELECT s.id,s.slug,s.name,s.emoji,s.platform,s.description,s."outputKind" FROM "ContentSkill" s WHERE s.enabled=true AND (s."isBuiltin"=true OR s."tenantId"=$1) AND (s."isBuiltin"=false OR EXISTS (SELECT 1 FROM "SkillInstall" i WHERE i."skillId"=s.id AND i."tenantId"=$1 AND i.enabled=true)) ORDER BY s.name ASC`, tenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ContentSkillRec
	for rows.Next() {
		var s ContentSkillRec
		if err := rows.Scan(&s.ID, &s.Slug, &s.Name, &s.Emoji, &s.Platform, &s.Description, &s.OutputKind); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

func (p *Postgres) CoverStylePresets(ctx context.Context, ws string, take int) ([]map[string]any, error) {
	rows, err := p.Pool.Query(ctx, `SELECT id,name,COALESCE(description,'') FROM "CoverStylePreset" WHERE "workspaceId"=$1 ORDER BY "createdAt" DESC LIMIT $2`, ws, take)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []map[string]any
	for rows.Next() {
		var id, name, desc string
		if err := rows.Scan(&id, &name, &desc); err != nil {
			return nil, err
		}
		out = append(out, map[string]any{"id": id, "name": name, "description": desc})
	}
	return out, rows.Err()
}

func (p *Postgres) AdvisorCounts(ctx context.Context, accountID, draftID string) (int, int, error) {
	var sessions, adopted int
	err := p.Pool.QueryRow(ctx, `SELECT count(*) FROM "AdvisorSession" WHERE "accountId"=$1 AND "draftRef"=$2`, accountID, draftID).Scan(&sessions)
	if err != nil {
		return 0, 0, nil
	}
	_ = p.Pool.QueryRow(ctx, `SELECT count(*) FROM "AdvisorOpinion" o JOIN "AdvisorSession" s ON s.id=o."sessionId" WHERE o.adopted=true AND s."accountId"=$1 AND s."draftRef"=$2`, accountID, draftID).Scan(&adopted)
	return sessions, adopted, nil
}

func metricsViews(raw string) float64 {
	var m struct {
		Views float64 `json:"views"`
	}
	_ = json.Unmarshal([]byte(raw), &m)
	return m.Views
}

// ── Memory ──

func (m *Memory) DraftsListLite(_ context.Context, accountID string) ([]DraftLite, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []DraftLite
	for _, d := range m.Drafts {
		if d.AccountID != accountID {
			continue
		}
		lite := DraftLite{ID: d.ID, Title: d.Title, Status: d.Status, Platform: d.Platform, TopicID: d.TopicID, ParentDraftID: d.ParentDraftID, CoverAssetID: d.CoverAssetID, VersionCount: len(m.Versions[d.ID])}
		if vs := m.Versions[d.ID]; len(vs) > 0 {
			lite.LatestSeq = vs[len(vs)-1].Seq
			lite.LatestAuthor = vs[len(vs)-1].AuthorType
		}
		out = append(out, lite)
	}
	return out, nil
}

func (m *Memory) VersionsRecent(_ context.Context, draftID string, take int) ([]VersionRec, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	vs := m.Versions[draftID]
	var out []VersionRec
	for i := len(vs) - 1; i >= 0 && len(out) < take; i-- {
		out = append(out, vs[i])
	}
	return out, nil
}

func (m *Memory) DraftFamilyOf(_ context.Context, accountID, draftID string) ([]FamilyMember, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	byID := map[string]DraftRec{}
	for _, d := range m.Drafts {
		byID[d.ID] = d
	}
	root := draftID
	for i := 0; i < 10; i++ {
		d, ok := byID[root]
		if !ok || d.ParentDraftID == nil || *d.ParentDraftID == "" {
			break
		}
		root = *d.ParentDraftID
	}
	var out []FamilyMember
	for _, d := range m.Drafts {
		if d.AccountID == accountID && (d.ID == root || (d.ParentDraftID != nil && *d.ParentDraftID == root)) {
			out = append(out, FamilyMember{DraftID: d.ID, Platform: d.Platform, Title: d.Title, Status: d.Status, ParentDraftID: d.ParentDraftID})
		}
	}
	return out, nil
}

func (m *Memory) MaterialsLite(_ context.Context, accountID string, take int) ([]MaterialLite, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []MaterialLite
	for _, mt := range m.Materials {
		if mt.AccountID == accountID && (mt.Type == "experience" || mt.Type == "case" || mt.Type == "opinion") {
			out = append(out, MaterialLite{Type: mt.Type}) // 内存素材行只有类型（测试种子口径），PG 回全字段
		}
	}
	if len(out) > take {
		out = out[:take]
	}
	return out, nil
}

func (m *Memory) InstalledSkillsLite(_ context.Context, tenantID string) ([]ContentSkillRec, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []ContentSkillRec
	for _, s := range m.Skills {
		if s.IsBuiltin || (s.TenantID != nil && *s.TenantID == tenantID) {
			out = append(out, s)
		}
	}
	return out, nil
}

func (m *Memory) CoverStylePresets(_ context.Context, _ string, _ int) ([]map[string]any, error) {
	return []map[string]any{}, nil
}

func (m *Memory) AdvisorCounts(_ context.Context, _, _ string) (int, int, error) { return 0, 0, nil }
