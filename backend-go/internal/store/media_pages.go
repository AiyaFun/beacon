package store

// images/library/material 三页读面与素材写面（轮10）。
// 图库列表/置顶/删除复用 StudioStore 的 MediaListLibrary/MediaPin/MediaDelete（同一落库面）；
// 这里补生成图列表（cover/illustration）、剪藏列表、方舟渠道计数与素材全字段 CRUD。
// 素材写面同 material/actions.ts（类型白名单、内容 4–2000 字、标签 ≤5×20、上限 100 条）。

import (
	"context"
	"sort"
	"strings"
	"time"
)

type ClipFull struct {
	ID, Title string
	URL       *string
	Author    *string
	Platform  *string
	Note      *string
	Summary   *string
	Points    string
	Analysis  *string
	Content   *string
	State     string
	CreatedAt time.Time
}

type MaterialFull struct {
	ID, Type, Content, Tags string
	CreatedAt               time.Time
}

type MediaPagesStore interface {
	ImagesGenerated(ctx context.Context, workspaceID string, take int) ([]MediaRec, error)
	LibraryClips(ctx context.Context, workspaceID, accountID string) ([]ClipFull, error)
	ArkChannelCount(ctx context.Context, tenantID string) (int, error)
	MaterialsFull(ctx context.Context, accountID string) ([]MaterialFull, error)
	MaterialCount(ctx context.Context, accountID string) (int, error)
	MaterialCreate(ctx context.Context, accountID, typ, content, tagsJSON string) (string, error)
	MaterialUpdate(ctx context.Context, accountID, id, content, tagsJSON string) (bool, error)
	MaterialDelete(ctx context.Context, accountID, id string) (bool, error)
	InspirationSetState(ctx context.Context, workspaceID, id, state string, clearUsed bool) (bool, error)
	ClipUpsert(ctx context.Context, in ClipUpsertInput) (string, bool, error)
	InspirationDelete(ctx context.Context, workspaceID, id string) (bool, error)
}

func (p *Postgres) ImagesGenerated(ctx context.Context, workspaceID string, take int) ([]MediaRec, error) {
	return p.scanMedia(ctx, `SELECT `+mediaCols+` FROM "MediaAsset" WHERE "workspaceId"=$1 AND kind IN ('cover','illustration') ORDER BY "createdAt" DESC LIMIT $2`, workspaceID, take)
}

func (p *Postgres) LibraryClips(ctx context.Context, workspaceID, accountID string) ([]ClipFull, error) {
	rows, err := p.Pool.Query(ctx, `SELECT id,title,url,author,platform,note,summary,points,analysis,content,state,"createdAt" FROM "InspirationItem" WHERE "workspaceId"=$1 AND source='clip' AND ("accountId" IS NULL OR "accountId"=$2) ORDER BY "createdAt" DESC LIMIT 200`, workspaceID, accountID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ClipFull
	for rows.Next() {
		var r ClipFull
		if err := rows.Scan(&r.ID, &r.Title, &r.URL, &r.Author, &r.Platform, &r.Note, &r.Summary, &r.Points, &r.Analysis, &r.Content, &r.State, &r.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (p *Postgres) InspirationSetState(ctx context.Context, workspaceID, id, state string, clearUsed bool) (bool, error) {
	tag, err := p.Pool.Exec(ctx, `UPDATE "InspirationItem" SET state=$3, "usedAt"=CASE WHEN $4 THEN NULL ELSE "usedAt" END WHERE id=$1 AND "workspaceId"=$2`, id, workspaceID, state, clearUsed)
	return tag.RowsAffected() > 0, err
}

func (p *Postgres) InspirationDelete(ctx context.Context, workspaceID, id string) (bool, error) {
	tag, err := p.Pool.Exec(ctx, `DELETE FROM "InspirationItem" WHERE id=$1 AND "workspaceId"=$2`, id, workspaceID)
	return tag.RowsAffected() > 0, err
}

func (p *Postgres) ArkChannelCount(ctx context.Context, tenantID string) (int, error) {
	var n int
	err := p.Pool.QueryRow(ctx, `SELECT count(*) FROM "ModelProvider" WHERE "tenantId"=$1 AND vendor='doubao' AND status<>'failed'`, tenantID).Scan(&n)
	return n, err
}

func (p *Postgres) MaterialsFull(ctx context.Context, accountID string) ([]MaterialFull, error) {
	rows, err := p.Pool.Query(ctx, `SELECT id,type,content,tags,"createdAt" FROM "Material" WHERE "accountId"=$1 ORDER BY "createdAt" DESC`, accountID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []MaterialFull
	for rows.Next() {
		var r MaterialFull
		if err := rows.Scan(&r.ID, &r.Type, &r.Content, &r.Tags, &r.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (p *Postgres) MaterialCount(ctx context.Context, accountID string) (int, error) {
	var n int
	err := p.Pool.QueryRow(ctx, `SELECT count(*) FROM "Material" WHERE "accountId"=$1`, accountID).Scan(&n)
	return n, err
}

func (p *Postgres) MaterialCreate(ctx context.Context, accountID, typ, content, tagsJSON string) (string, error) {
	id := newCUIDish()
	_, err := p.Pool.Exec(ctx, `INSERT INTO "Material"(id,"accountId",type,content,tags) VALUES($1,$2,$3,$4,$5)`, id, accountID, typ, content, tagsJSON)
	return id, err
}

func (p *Postgres) MaterialUpdate(ctx context.Context, accountID, id, content, tagsJSON string) (bool, error) {
	tag, err := p.Pool.Exec(ctx, `UPDATE "Material" SET content=$3,tags=$4,"updatedAt"=now() WHERE id=$1 AND "accountId"=$2`, id, accountID, content, tagsJSON)
	return tag.RowsAffected() > 0, err
}

func (p *Postgres) MaterialDelete(ctx context.Context, accountID, id string) (bool, error) {
	tag, err := p.Pool.Exec(ctx, `DELETE FROM "Material" WHERE id=$1 AND "accountId"=$2`, id, accountID)
	return tag.RowsAffected() > 0, err
}

// ── Memory ──

func (m *Memory) ImagesGenerated(_ context.Context, workspaceID string, take int) ([]MediaRec, error) {
	var out []MediaRec
	for _, r := range m.MediaAssets {
		if r.WorkspaceID == workspaceID && (r.Kind == "cover" || r.Kind == "illustration") {
			out = append(out, r)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	if len(out) > take {
		out = out[:take]
	}
	return out, nil
}

func (m *Memory) LibraryClips(_ context.Context, workspaceID, accountID string) ([]ClipFull, error) {
	var out []ClipFull
	for _, in := range m.ClipsSeed {
		if in.WorkspaceID == workspaceID && (in.AccountID == nil || *in.AccountID == accountID) {
			out = append(out, in.Row)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	if len(out) > 200 {
		out = out[:200]
	}
	return out, nil
}

func (m *Memory) InspirationSetState(_ context.Context, workspaceID, id, state string, clearUsed bool) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	found := false
	for i := range m.Inspirations {
		if m.Inspirations[i].ID == id && m.Inspirations[i].WorkspaceID == workspaceID {
			m.Inspirations[i].State = state
			found = true
		}
	}
	for i := range m.ClipsSeed {
		if m.ClipsSeed[i].Row.ID == id && m.ClipsSeed[i].WorkspaceID == workspaceID {
			m.ClipsSeed[i].Row.State = state
			found = true
		}
	}
	return found, nil
}

func (m *Memory) InspirationDelete(_ context.Context, workspaceID, id string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	found := false
	for i := range m.Inspirations {
		if m.Inspirations[i].ID == id && m.Inspirations[i].WorkspaceID == workspaceID {
			m.Inspirations = append(m.Inspirations[:i], m.Inspirations[i+1:]...)
			found = true
			break
		}
	}
	for i := range m.ClipsSeed {
		if m.ClipsSeed[i].Row.ID == id && m.ClipsSeed[i].WorkspaceID == workspaceID {
			m.ClipsSeed = append(m.ClipsSeed[:i], m.ClipsSeed[i+1:]...)
			found = true
			break
		}
	}
	return found, nil
}

func (m *Memory) ArkChannelCount(_ context.Context, tenantID string) (int, error) {
	return m.ArkChannels, nil
}

func (m *Memory) MaterialsFull(_ context.Context, accountID string) ([]MaterialFull, error) {
	var out []MaterialFull
	for _, mt := range m.MaterialsFullSeed {
		if mt.AccountID == accountID {
			out = append(out, mt.Row)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out, nil
}

func (m *Memory) MaterialCount(_ context.Context, accountID string) (int, error) {
	n := 0
	for _, mt := range m.MaterialsFullSeed {
		if mt.AccountID == accountID {
			n++
		}
	}
	return n, nil
}

func (m *Memory) MaterialCreate(_ context.Context, accountID, typ, content, tagsJSON string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	id := "mt" + time.Now().Format("150405.000000")
	m.MaterialsFullSeed = append(m.MaterialsFullSeed, struct {
		AccountID string
		Row       MaterialFull
	}{accountID, MaterialFull{ID: id, Type: typ, Content: content, Tags: tagsJSON, CreatedAt: time.Now()}})
	return id, nil
}

func (m *Memory) MaterialUpdate(_ context.Context, accountID, id, content, tagsJSON string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, mt := range m.MaterialsFullSeed {
		if mt.Row.ID == id && mt.AccountID == accountID {
			m.MaterialsFullSeed[i].Row.Content = content
			m.MaterialsFullSeed[i].Row.Tags = tagsJSON
			return true, nil
		}
	}
	return false, nil
}

func (m *Memory) MaterialDelete(_ context.Context, accountID, id string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, mt := range m.MaterialsFullSeed {
		if mt.Row.ID == id && mt.AccountID == accountID {
			m.MaterialsFullSeed = append(m.MaterialsFullSeed[:i], m.MaterialsFullSeed[i+1:]...)
			return true, nil
		}
	}
	return false, nil
}

// ClipUpsertInput 是剪藏落库口径（对位 summarizeAndStore 的 data）。
type ClipUpsertInput struct {
	WorkspaceID string
	AccountID   *string
	Title       string
	URL         *string
	Platform    *string
	Author      *string
	Note        *string
	Content     string
	Summary     *string
	PointsJSON  string
	Analysis    *string
	// TagsJSON 仅新建时落（对位 TS create 带 tags、update 不动 tags）；空 = '[]'。
	TagsJSON string
}

// ClipUpsert 同工作区同 URL 更新、否则新建（state=open）。双实现同 MediaPagesStore。
func (p *Postgres) ClipUpsert(ctx context.Context, in ClipUpsertInput) (string, bool, error) {
	if in.URL != nil {
		var id string
		err := p.Pool.QueryRow(ctx, `SELECT id FROM "InspirationItem" WHERE "workspaceId"=$1 AND url=$2 LIMIT 1`, in.WorkspaceID, *in.URL).Scan(&id)
		if err == nil && id != "" {
			_, uerr := p.Pool.Exec(ctx, `UPDATE "InspirationItem" SET title=$3,platform=$4,author=$5,note=$6,content=$7,summary=$8,points=$9,analysis=$10,source='clip',"clippedAt"=now(),state='open' WHERE id=$1 AND "workspaceId"=$2`,
				id, in.WorkspaceID, in.Title, in.Platform, in.Author, in.Note, in.Content, in.Summary, in.PointsJSON, in.Analysis)
			return id, true, uerr
		}
	}
	id := newCUIDish()
	tags := in.TagsJSON
	if strings.TrimSpace(tags) == "" {
		tags = "[]"
	}
	_, err := p.Pool.Exec(ctx, `INSERT INTO "InspirationItem"(id,"workspaceId","accountId",title,url,platform,author,note,source,content,summary,points,analysis,state,tags) VALUES($1,$2,$3,$4,$5,$6,$7,$8,'clip',$9,$10,$11,$12,'open',$13)`,
		id, in.WorkspaceID, in.AccountID, in.Title, in.URL, in.Platform, in.Author, in.Note, in.Content, in.Summary, in.PointsJSON, in.Analysis, tags)
	return id, false, err
}

func (m *Memory) ClipUpsert(_ context.Context, in ClipUpsertInput) (string, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if in.URL != nil {
		for i := range m.ClipsSeed {
			c := &m.ClipsSeed[i]
			if c.WorkspaceID == in.WorkspaceID && c.Row.URL != nil && *c.Row.URL == *in.URL {
				c.Row.Title = in.Title
				c.Row.Platform = in.Platform
				c.Row.Author = in.Author
				c.Row.Note = in.Note
				c.Row.Content = &in.Content
				c.Row.Summary = in.Summary
				c.Row.Points = in.PointsJSON
				c.Row.Analysis = in.Analysis
				c.Row.State = "open"
				return c.Row.ID, true, nil
			}
		}
	}
	id := newCUIDish()
	m.ClipsSeed = append(m.ClipsSeed, struct {
		WorkspaceID string
		AccountID   *string
		Row         ClipFull
	}{WorkspaceID: in.WorkspaceID, AccountID: in.AccountID, Row: ClipFull{
		ID: id, Title: in.Title, URL: in.URL, Author: in.Author, Platform: in.Platform,
		Note: in.Note, Summary: in.Summary, Points: in.PointsJSON, Analysis: in.Analysis,
		Content: &in.Content, State: "open", CreatedAt: time.Now(),
	}})
	return id, false, nil
}
