package store

import (
	"context"
	"time"
)

func (p *Postgres) GetWorkspaceConfig(ctx context.Context, ws string) (string, bool, error) {
	var cfg *string
	var br bool
	err := p.Pool.QueryRow(ctx, `SELECT "agentToolConfig","browserReadEnabled" FROM "Workspace" WHERE id=$1`, ws).Scan(&cfg, &br)
	if err != nil {
		return "", false, err
	}
	s := ""
	if cfg != nil {
		s = *cfg
	}
	return s, br, nil
}
func (p *Postgres) SetAgentToolConfig(ctx context.Context, ws, cfg string) error {
	_, err := p.Pool.Exec(ctx, `UPDATE "Workspace" SET "agentToolConfig"=$2 WHERE id=$1`, ws, cfg)
	return err
}
func (p *Postgres) SetBrowserReadEnabled(ctx context.Context, ws string, enabled bool) error {
	_, err := p.Pool.Exec(ctx, `UPDATE "Workspace" SET "browserReadEnabled"=$2 WHERE id=$1`, ws, enabled)
	return err
}
func (p *Postgres) CancelPendingBrowserTask(ctx context.Context, ws, taskID string) (bool, error) {
	tag, err := p.Pool.Exec(ctx, `UPDATE "BrowserTask" SET status='cancelled', error='你取消了这个任务' WHERE id=$1 AND "workspaceId"=$2 AND status='pending'`, taskID, ws)
	return tag.RowsAffected() > 0, err
}
func (p *Postgres) GetTopic(ctx context.Context, accountID, topicID string) (*Topic, error) {
	var t Topic
	err := p.Pool.QueryRow(ctx, `SELECT id,"accountId",title,COALESCE(angle,''),COALESCE("sourceType",''),"sourceRef",COALESCE(state,'') FROM "TopicIdea" WHERE id=$1 AND "accountId"=$2`, topicID, accountID).Scan(&t.ID, &t.AccountID, &t.Title, &t.Angle, &t.SourceType, &t.SourceRef, &t.State)
	if err != nil {
		return nil, nil
	}
	return &t, nil
}
func (p *Postgres) VoteTopic(ctx context.Context, topicID, memberID, value string) error {
	var id, val string
	err := p.Pool.QueryRow(ctx, `SELECT id,value FROM "TopicVote" WHERE "topicId"=$1 AND "memberId"=$2`, topicID, memberID).Scan(&id, &val)
	if err == nil {
		if val == value {
			_, err = p.Pool.Exec(ctx, `DELETE FROM "TopicVote" WHERE id=$1`, id)
			return err
		}
		_, err = p.Pool.Exec(ctx, `UPDATE "TopicVote" SET value=$2 WHERE id=$1`, id, value)
		return err
	}
	_, err = p.Pool.Exec(ctx, `INSERT INTO "TopicVote"(id,"topicId","memberId",value) VALUES($1,$2,$3,$4)`, newCUIDish(), topicID, memberID, value)
	return err
}
func (p *Postgres) SetTopicState(ctx context.Context, topicID, state string, rejectReason *string) error {
	if rejectReason != nil {
		_, err := p.Pool.Exec(ctx, `UPDATE "TopicIdea" SET state=$2,"rejectReason"=$3 WHERE id=$1`, topicID, state, *rejectReason)
		return err
	}
	_, err := p.Pool.Exec(ctx, `UPDATE "TopicIdea" SET state=$2 WHERE id=$1`, topicID, state)
	return err
}
func (p *Postgres) MarkInspirationUsed(ctx context.Context, id string) error {
	_, err := p.Pool.Exec(ctx, `UPDATE "InspirationItem" SET state='used',"usedAt"=now() WHERE id=$1`, id)
	return err
}
func (p *Postgres) WritePreferenceMemory(ctx context.Context, ws, accountID, typ, content string, confidence float64) error {
	var id string
	var acc any
	if accountID != "" {
		acc = accountID
	}
	err := p.Pool.QueryRow(ctx, `SELECT id FROM "MemoryEntry" WHERE "workspaceId"=$1 AND "accountId" IS NOT DISTINCT FROM $2 AND type=$3 AND content=$4 LIMIT 1`, ws, acc, typ, content).Scan(&id)
	if err == nil {
		_, err = p.Pool.Exec(ctx, `UPDATE "MemoryEntry" SET "hitCount"="hitCount"+1, confidence=confidence+0.2 WHERE id=$1`, id)
		return err
	}
	_, err = p.Pool.Exec(ctx, `INSERT INTO "MemoryEntry"(id,"workspaceId","accountId",type,content,confidence) VALUES($1,$2,$3,$4,$5,$6)`, newCUIDish(), ws, acc, typ, content, confidence)
	return err
}

func scanPublishRec(rows interface{ Scan(...any) error }) (*PublishRec, error) {
	var r PublishRec
	if err := rows.Scan(&r.ID, &r.AccountID, &r.Platform, &r.Title, &r.PlatformItemID, &r.NeedsBackfill, &r.FromRecommend, &r.PublishedAt, &r.Metrics); err != nil {
		return nil, err
	}
	return &r, nil
}

const pubCols = `id,"accountId",platform,title,"platformItemId","needsBackfill","fromRecommend","publishedAt",metrics`

func (p *Postgres) DataGetRecord(ctx context.Context, accountID, id string) (*PublishRec, error) {
	r, err := scanPublishRec(p.Pool.QueryRow(ctx, `SELECT `+pubCols+` FROM "PublishRecord" WHERE id=$1 AND "accountId"=$2`, id, accountID))
	if err != nil {
		return nil, nil
	}
	return r, nil
}
func (p *Postgres) DataFindByItemID(ctx context.Context, accountID, itemID string) (*PublishRec, error) {
	r, err := scanPublishRec(p.Pool.QueryRow(ctx, `SELECT `+pubCols+` FROM "PublishRecord" WHERE "accountId"=$1 AND "platformItemId"=$2 LIMIT 1`, accountID, itemID))
	if err != nil {
		return nil, nil
	}
	return r, nil
}
func (p *Postgres) DataCreateRecord(ctx context.Context, rec PublishRec) (string, error) {
	id := newCUIDish()
	_, err := p.Pool.Exec(ctx, `INSERT INTO "PublishRecord"(id,"accountId",platform,"platformItemId","needsBackfill","fromRecommend",metrics) VALUES($1,$2,$3,$4,$5,$6,$7)`, id, rec.AccountID, rec.Platform, rec.PlatformItemID, rec.NeedsBackfill, rec.FromRecommend, rec.Metrics)
	return id, err
}
func (p *Postgres) DataUpdateRecordMetrics(ctx context.Context, id, metricsJSON string) error {
	_, err := p.Pool.Exec(ctx, `UPDATE "PublishRecord" SET metrics=$2,"needsBackfill"=false WHERE id=$1`, id, metricsJSON)
	return err
}
func (p *Postgres) DataAttachItemID(ctx context.Context, accountID, id, itemID string) (bool, error) {
	var clashID string
	err := p.Pool.QueryRow(ctx, `SELECT id FROM "PublishRecord" WHERE "accountId"=$1 AND "platformItemId"=$2 AND id<>$3 LIMIT 1`, accountID, itemID, id).Scan(&clashID)
	if err == nil {
		return true, nil
	}
	_, err = p.Pool.Exec(ctx, `UPDATE "PublishRecord" SET "platformItemId"=$2,"needsBackfill"=false WHERE id=$1`, id, itemID)
	return false, err
}
func (p *Postgres) DataAddSnapshot(ctx context.Context, publishID, metricsJSON string) error {
	_, err := p.Pool.Exec(ctx, `INSERT INTO "PerformanceSnapshot"(id,"publishId",metrics) VALUES($1,$2,$3)`, newCUIDish(), publishID, metricsJSON)
	return err
}
func (p *Postgres) DataImportOwnPost(ctx context.Context, accountID, platform, title string, publishedAt *time.Time, metricsJSON string) error {
	_, err := p.Pool.Exec(ctx, `INSERT INTO "OwnPost"(id,"accountId",platform,title,"publishedAt",metrics) VALUES($1,$2,$3,$4,$5,$6)`, newCUIDish(), accountID, platform, title, publishedAt, metricsJSON)
	return err
}
func (p *Postgres) DataListRecords(ctx context.Context, accountID string) ([]PublishRec, error) {
	rows, err := p.Pool.Query(ctx, `SELECT `+pubCols+` FROM "PublishRecord" WHERE "accountId"=$1 ORDER BY "publishedAt" DESC NULLS LAST`, accountID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []PublishRec
	for rows.Next() {
		r, err := scanPublishRec(rows)
		if err != nil {
			return nil, err
		}
		srows, serr := p.Pool.Query(ctx, `SELECT "takenAt",metrics,source,milestone FROM "PerformanceSnapshot" WHERE "publishId"=$1 ORDER BY "takenAt" ASC`, r.ID)
		if serr == nil {
			for srows.Next() {
				var s SnapshotRec
				if err := srows.Scan(&s.TakenAt, &s.Metrics, &s.Source, &s.Milestone); err == nil {
					r.Snapshots = append(r.Snapshots, s)
				}
			}
			srows.Close()
		}
		out = append(out, *r)
	}
	return out, rows.Err()
}
