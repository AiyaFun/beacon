package store

import (
	"context"
	"encoding/json"
	"time"
)

const draftCols = `id,"accountId",title,platform,status,"topicId","parentDraftId","coverAssetId"`

func (p *Postgres) scanDraft(ctx context.Context, q string, args ...any) (*DraftRec, error) {
	var d DraftRec
	err := p.Pool.QueryRow(ctx, q, args...).Scan(&d.ID, &d.AccountID, &d.Title, &d.Platform, &d.Status, &d.TopicID, &d.ParentDraftID, &d.CoverAssetID)
	if err != nil {
		return nil, nil
	}
	return &d, nil
}
func (p *Postgres) DraftByAccount(ctx context.Context, accountID, id string) (*DraftRec, error) {
	return p.scanDraft(ctx, `SELECT `+draftCols+` FROM "Draft" WHERE id=$1 AND "accountId"=$2`, id, accountID)
}
func (p *Postgres) DraftByWorkspace(ctx context.Context, ws, id string) (*DraftRec, error) {
	return p.scanDraft(ctx, `SELECT d.id,d."accountId",d.title,d.platform,d.status,d."topicId",d."parentDraftId",d."coverAssetId" FROM "Draft" d JOIN "CreatorAccount" a ON a.id=d."accountId" WHERE d.id=$1 AND a."workspaceId"=$2`, id, ws)
}
func (p *Postgres) DraftCreate(ctx context.Context, rec DraftRec) (string, error) {
	id := newCUIDish()
	st := rec.Status
	if st == "" {
		st = "editing"
	}
	_, err := p.Pool.Exec(ctx, `INSERT INTO "Draft"(id,"accountId","topicId",title,platform,status,"parentDraftId","updatedAt") VALUES($1,$2,$3,$4,$5,$6,$7,now())`, id, rec.AccountID, rec.TopicID, rec.Title, rec.Platform, st, rec.ParentDraftID)
	if err != nil {
		return "", err
	}
	return id, nil
}
func (p *Postgres) DraftTouch(ctx context.Context, id string) error {
	_, err := p.Pool.Exec(ctx, `UPDATE "Draft" SET "updatedAt"=now() WHERE id=$1`, id)
	return err
}
func (p *Postgres) DraftSetStatus(ctx context.Context, id, status string) error {
	_, err := p.Pool.Exec(ctx, `UPDATE "Draft" SET status=$2,"updatedAt"=now() WHERE id=$1`, id, status)
	return err
}
func (p *Postgres) DraftSetTitle(ctx context.Context, id, title string) error {
	_, err := p.Pool.Exec(ctx, `UPDATE "Draft" SET title=$2,"updatedAt"=now() WHERE id=$1`, id, title)
	return err
}
func (p *Postgres) DraftSetCover(ctx context.Context, id string, assetID *string) error {
	_, err := p.Pool.Exec(ctx, `UPDATE "Draft" SET "coverAssetId"=$2,"updatedAt"=now() WHERE id=$1`, id, assetID)
	return err
}
func (p *Postgres) DraftClearCoverByAsset(ctx context.Context, assetID string) error {
	_, err := p.Pool.Exec(ctx, `UPDATE "Draft" SET "coverAssetId"=NULL WHERE "coverAssetId"=$1`, assetID)
	return err
}
func (p *Postgres) DraftDelete(ctx context.Context, id string) error {
	_, err := p.Pool.Exec(ctx, `DELETE FROM "Draft" WHERE id=$1`, id)
	return err
}
func (p *Postgres) AccountPersonaPlatforms(ctx context.Context, accountID string) ([]string, bool, error) {
	var card *string
	err := p.Pool.QueryRow(ctx, `SELECT "personaCard" FROM "CreatorAccount" WHERE id=$1`, accountID).Scan(&card)
	if err != nil {
		return nil, false, nil
	}
	if card == nil || *card == "" {
		return nil, true, nil
	}
	var obj struct {
		Platforms []string `json:"platforms"`
	}
	_ = json.Unmarshal([]byte(*card), &obj)
	return obj.Platforms, true, nil
}
func (p *Postgres) LastVersion(ctx context.Context, draftID string) (int, string, bool, error) {
	var seq int
	var content string
	err := p.Pool.QueryRow(ctx, `SELECT seq,content FROM "DraftVersion" WHERE "draftId"=$1 ORDER BY seq DESC LIMIT 1`, draftID).Scan(&seq, &content)
	if err != nil {
		return 0, "", false, nil
	}
	return seq, content, true, nil
}
func (p *Postgres) VersionGet(ctx context.Context, draftID string, seq int) (*VersionRec, error) {
	var v VersionRec
	err := p.Pool.QueryRow(ctx, `SELECT seq,"authorType",content,"diffFromPrev" FROM "DraftVersion" WHERE "draftId"=$1 AND seq=$2`, draftID, seq).Scan(&v.Seq, &v.AuthorType, &v.Content, &v.Diff)
	if err != nil {
		return nil, nil
	}
	return &v, nil
}
func (p *Postgres) VersionCreate(ctx context.Context, draftID string, seq int, author, content, diff string) error {
	_, err := p.Pool.Exec(ctx, `INSERT INTO "DraftVersion"(id,"draftId",seq,"authorType",content,"diffFromPrev") VALUES($1,$2,$3,$4,$5,$6)`, newCUIDish(), draftID, seq, author, content, diff)
	return err
}
func (p *Postgres) TopicInfo(ctx context.Context, topicID string) (string, string, error) {
	var angle, st *string
	err := p.Pool.QueryRow(ctx, `SELECT angle,"sourceType" FROM "TopicIdea" WHERE id=$1`, topicID).Scan(&angle, &st)
	if err != nil {
		return "", "", nil
	}
	a, s := "", ""
	if angle != nil {
		a = *angle
	}
	if st != nil {
		s = *st
	}
	return a, s, nil
}
func (p *Postgres) WorkItemBlocking(ctx context.Context, ws, draftID string) (int, error) {
	var n int
	err := p.Pool.QueryRow(ctx, `SELECT count(*) FROM "ContentWorkItem" WHERE "draftId"=$1 AND "workspaceId"=$2 AND status='open'`, draftID, ws).Scan(&n)
	return n, err
}
func (p *Postgres) PublishDetachDraft(ctx context.Context, accountID, draftID string) error {
	_, err := p.Pool.Exec(ctx, `UPDATE "PublishRecord" SET "draftId"=NULL WHERE "draftId"=$1 AND "accountId"=$2`, draftID, accountID)
	return err
}
func (p *Postgres) SetTopicStateByID(ctx context.Context, topicID, state string) error {
	_, err := p.Pool.Exec(ctx, `UPDATE "TopicIdea" SET state=$2 WHERE id=$1`, topicID, state)
	return err
}

const regCols = `id,"accountId",platform,"draftId","topicId",COALESCE(title,''),COALESCE("contentText",''),"platformItemId","needsBackfill","fromRecommend"`

func (p *Postgres) scanReg(ctx context.Context, q string, args ...any) (*RegRecord, error) {
	var rec RegRecord
	err := p.Pool.QueryRow(ctx, q, args...).Scan(&rec.ID, &rec.AccountID, &rec.Platform, &rec.DraftID, &rec.TopicID, &rec.Title, &rec.ContentText, &rec.PlatformItemID, &rec.NeedsBackfill, &rec.FromRecommend)
	if err != nil {
		return nil, nil
	}
	return &rec, nil
}
func (p *Postgres) RegPrior(ctx context.Context, accountID, draftID, platform string) (*RegRecord, error) {
	return p.scanReg(ctx, `SELECT `+regCols+` FROM "PublishRecord" WHERE "accountId"=$1 AND "draftId"=$2 AND platform=$3 ORDER BY "publishedAt" ASC LIMIT 1`, accountID, draftID, platform)
}
func (p *Postgres) RegOwner(ctx context.Context, accountID, itemID string) (*RegRecord, error) {
	return p.scanReg(ctx, `SELECT `+regCols+` FROM "PublishRecord" WHERE "accountId"=$1 AND "platformItemId"=$2`, accountID, itemID)
}
func (p *Postgres) RegCreate(ctx context.Context, rec RegRecord) (string, error) {
	id := newCUIDish()
	_, err := p.Pool.Exec(ctx, `INSERT INTO "PublishRecord"(id,"accountId","topicId","draftId",platform,title,"contentText","platformItemId","needsBackfill","fromRecommend") VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`,
		id, rec.AccountID, rec.TopicID, rec.DraftID, rec.Platform, rec.Title, rec.ContentText, rec.PlatformItemID, rec.NeedsBackfill, rec.FromRecommend)
	if err != nil {
		return "", err
	}
	return id, nil
}
func (p *Postgres) RegUpdate(ctx context.Context, id string, rec RegRecord) error {
	_, err := p.Pool.Exec(ctx, `UPDATE "PublishRecord" SET "topicId"=$2,"draftId"=$3,title=$4,"contentText"=$5,"platformItemId"=$6,"needsBackfill"=$7 WHERE id=$1`,
		id, rec.TopicID, rec.DraftID, rec.Title, rec.ContentText, rec.PlatformItemID, rec.NeedsBackfill)
	return err
}
func (p *Postgres) RegDelete(ctx context.Context, id string) error {
	_, err := p.Pool.Exec(ctx, `DELETE FROM "PublishRecord" WHERE id=$1`, id)
	return err
}

func (p *Postgres) StyleList(ctx context.Context, ws string) ([]StylePresetRec, error) {
	rows, err := p.Pool.Query(ctx, `SELECT id,"workspaceId",name,description FROM "CoverStylePreset" WHERE "workspaceId"=$1 ORDER BY "createdAt" DESC LIMIT 20`, ws)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []StylePresetRec{}
	for rows.Next() {
		var r StylePresetRec
		if err := rows.Scan(&r.ID, &r.WorkspaceID, &r.Name, &r.Description); err == nil {
			out = append(out, r)
		}
	}
	return out, nil
}
func (p *Postgres) StyleCount(ctx context.Context, ws string) (int, error) {
	var n int
	err := p.Pool.QueryRow(ctx, `SELECT count(*) FROM "CoverStylePreset" WHERE "workspaceId"=$1`, ws).Scan(&n)
	return n, err
}
func (p *Postgres) StyleCreate(ctx context.Context, rec StylePresetRec) (string, error) {
	id := newCUIDish()
	_, err := p.Pool.Exec(ctx, `INSERT INTO "CoverStylePreset"(id,"workspaceId",name,description) VALUES($1,$2,$3,$4)`, id, rec.WorkspaceID, rec.Name, rec.Description)
	return id, err
}
func (p *Postgres) StyleDelete(ctx context.Context, ws, id string) (bool, error) {
	tag, err := p.Pool.Exec(ctx, `DELETE FROM "CoverStylePreset" WHERE id=$1 AND "workspaceId"=$2`, id, ws)
	return tag.RowsAffected() > 0, err
}

const mediaCols = `id,"workspaceId",kind,mime,COALESCE(meta,'{}'),"accountId","draftId",label,size,pinned,"createdAt"`

func (p *Postgres) scanMedia(ctx context.Context, q string, args ...any) ([]MediaRec, error) {
	rows, err := p.Pool.Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []MediaRec{}
	for rows.Next() {
		var m MediaRec
		if err := rows.Scan(&m.ID, &m.WorkspaceID, &m.Kind, &m.Mime, &m.Meta, &m.AccountID, &m.DraftID, &m.Label, &m.Size, &m.Pinned, &m.CreatedAt); err == nil {
			out = append(out, m)
		}
	}
	return out, nil
}
func (p *Postgres) MediaListLibrary(ctx context.Context, ws, accountID string) ([]MediaRec, error) {
	return p.scanMedia(ctx, `SELECT `+mediaCols+` FROM "MediaAsset" WHERE "workspaceId"=$1 AND kind IN ('portrait','background','brand') AND ("accountId"=$2 OR "accountId" IS NULL) ORDER BY "createdAt" DESC LIMIT 20`, ws, accountID)
}
func (p *Postgres) MediaListDraftCovers(ctx context.Context, ws, draftID string) ([]MediaRec, error) {
	return p.scanMedia(ctx, `SELECT `+mediaCols+` FROM "MediaAsset" WHERE "workspaceId"=$1 AND "draftId"=$2 AND kind='cover' ORDER BY "createdAt" DESC LIMIT 12`, ws, draftID)
}
func (p *Postgres) MediaCountLibrary(ctx context.Context, ws string) (int, error) {
	var n int
	err := p.Pool.QueryRow(ctx, `SELECT count(*) FROM "MediaAsset" WHERE "workspaceId"=$1 AND kind IN ('portrait','background','brand')`, ws).Scan(&n)
	return n, err
}
func (p *Postgres) MediaCreate(ctx context.Context, rec MediaCreateRec) (string, error) {
	id := newCUIDish()
	var consentAt any
	var consentVer any
	if rec.Consented {
		consentAt = time.Now()
		consentVer = rec.ConsentVersion
	}
	meta := rec.Meta
	if meta == "" {
		meta = "{}"
	}
	_, err := p.Pool.Exec(ctx, `INSERT INTO "MediaAsset"(id,"workspaceId","accountId","draftId",kind,mime,data,encrypted,size,label,meta,"consentAt","consentVersion") VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)`, id, rec.WorkspaceID, rec.AccountID, rec.DraftID, rec.Kind, rec.Mime, rec.Data, rec.Encrypted, rec.Size, rec.Label, meta, consentAt, consentVer)
	return id, err
}
func (p *Postgres) MediaDelete(ctx context.Context, ws, id string) (bool, error) {
	tag, err := p.Pool.Exec(ctx, `DELETE FROM "MediaAsset" WHERE id=$1 AND "workspaceId"=$2`, id, ws)
	return tag.RowsAffected() > 0, err
}
func (p *Postgres) MediaOwnedCover(ctx context.Context, ws, id string) (bool, error) {
	var n int
	err := p.Pool.QueryRow(ctx, `SELECT count(*) FROM "MediaAsset" WHERE id=$1 AND "workspaceId"=$2 AND kind='cover'`, id, ws).Scan(&n)
	return n > 0, err
}
func (p *Postgres) MediaPin(ctx context.Context, ws, id string, pinned bool) (bool, error) {
	tag, err := p.Pool.Exec(ctx, `UPDATE "MediaAsset" SET pinned=$3 WHERE id=$1 AND "workspaceId"=$2`, id, ws, pinned)
	return tag.RowsAffected() > 0, err
}
func (p *Postgres) RedlineWords(ctx context.Context) ([]RedlineWord, error) {
	rows, err := p.Pool.Query(ctx, `SELECT word,suggestion FROM "SensitiveWord" WHERE enabled=true AND tier='legal' AND action='block'`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []RedlineWord{}
	for rows.Next() {
		var w RedlineWord
		if err := rows.Scan(&w.Word, &w.Suggestion); err == nil {
			out = append(out, w)
		}
	}
	return out, nil
}
