package store

import (
	"context"
	"encoding/json"
	"time"
)

func (p *Postgres) JobAccounts(ctx context.Context) ([]JobAccount, error) {
	rows, err := p.Pool.Query(ctx, `SELECT a.id,a."workspaceId",w."tenantId",a.name,a.platform,a.handle,a."personaCard",w."automationConfig" FROM "CreatorAccount" a JOIN "Workspace" w ON w.id=a."workspaceId" WHERE a.status='active' AND a."workspaceId"<>$1`, DemoWorkspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []JobAccount
	for rows.Next() {
		var a JobAccount
		if err := rows.Scan(&a.ID, &a.WorkspaceID, &a.TenantID, &a.Name, &a.Platform, &a.Handle, &a.PersonaCard, &a.AutomationConfig); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func (p *Postgres) JobWorkspaces(ctx context.Context) ([]JobWorkspace, error) {
	rows, err := p.Pool.Query(ctx, `SELECT id,"tenantId","automationConfig" FROM "Workspace"`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []JobWorkspace
	for rows.Next() {
		var w JobWorkspace
		if err := rows.Scan(&w.ID, &w.TenantID, &w.AutomationConfig); err != nil {
			return nil, err
		}
		out = append(out, w)
	}
	return out, rows.Err()
}

func (p *Postgres) WorkspaceIDs(ctx context.Context) ([]string, error) {
	rows, err := p.Pool.Query(ctx, `SELECT id FROM "Workspace" WHERE id<>$1`, DemoWorkspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

func scanJobHot(rows interface {
	Next() bool
	Scan(...any) error
}) ([]JobHot, error) {
	var out []JobHot
	for rows.Next() {
		var h JobHot
		var url, extra *string
		var clusterID *string
		if err := rows.Scan(&h.ID, &h.Source, &h.Rank, &h.Title, &url, &h.Heat, &extra, &h.IsMock, &h.PeakRank, &h.PeakHeat, &h.Lifecycle, &h.FirstSeenAt, &h.LastSeenAt, &clusterID); err != nil {
			return nil, err
		}
		if url != nil {
			h.URL = *url
		}
		if extra != nil {
			h.Extra = *extra
		}
		if clusterID != nil {
			h.ClusterID = *clusterID
		}
		out = append(out, h)
	}
	return out, nil
}

const jobHotCols = `id,source,rank,title,url,heat,extra,"isMock","peakRank","peakHeat",lifecycle,"firstSeenAt","lastSeenAt","clusterId"`

func (p *Postgres) HotBySource(ctx context.Context, source string) ([]JobHot, error) {
	rows, err := p.Pool.Query(ctx, `SELECT `+jobHotCols+` FROM "HotItem" WHERE source=$1`, source)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanJobHot(rows)
}

func (p *Postgres) HotAllNonMock(ctx context.Context) ([]JobHot, error) {
	rows, err := p.Pool.Query(ctx, `SELECT `+jobHotCols+` FROM "HotItem" WHERE "isMock"=false ORDER BY heat DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanJobHot(rows)
}

func (p *Postgres) HotCreate(ctx context.Context, rs []JobHot) error {
	for _, h := range rs {
		extra := h.Extra
		if extra == "" {
			extra = "{}"
		}
		var url any
		if h.URL != "" {
			url = h.URL
		}
		if _, err := p.Pool.Exec(ctx, `INSERT INTO "HotItem"(id,source,rank,title,url,heat,extra,"isMock","fetchedAt","firstSeenAt","lastSeenAt","peakRank","peakHeat",lifecycle) VALUES($1,$2,$3,$4,$5,$6,$7,$8,now(),$9,$10,$11,$12,$13) ON CONFLICT (source,title) DO NOTHING`,
			newCUIDish(), h.Source, h.Rank, h.Title, url, h.Heat, extra, h.IsMock, h.FirstSeenAt, h.LastSeenAt, h.Rank, h.Heat, "rising"); err != nil {
			return err
		}
	}
	return nil
}

func (p *Postgres) HotUpdate(ctx context.Context, h JobHot) error {
	var url any
	if h.URL != "" {
		url = h.URL
	}
	extra := h.Extra
	if extra == "" {
		extra = "{}"
	}
	_, err := p.Pool.Exec(ctx, `UPDATE "HotItem" SET rank=$2,heat=$3,url=$4,extra=$5,"isMock"=$6,"fetchedAt"=now(),"lastSeenAt"=$7,"peakRank"=$8,"peakHeat"=$9,lifecycle=$10 WHERE id=$1`,
		h.ID, h.Rank, h.Heat, url, extra, h.IsMock, h.LastSeenAt, h.PeakRank, h.PeakHeat, h.Lifecycle)
	return err
}

func (p *Postgres) HotDeleteIDs(ctx context.Context, ids []string) error {
	_, err := p.Pool.Exec(ctx, `DELETE FROM "HotItem" WHERE id=ANY($1)`, ids)
	return err
}

func (p *Postgres) HotSetLifecycle(ctx context.Context, ids []string, stage string) error {
	_, err := p.Pool.Exec(ctx, `UPDATE "HotItem" SET lifecycle=$2 WHERE id=ANY($1)`, ids, stage)
	return err
}

func (p *Postgres) HotClearMock(ctx context.Context, source string) error {
	_, err := p.Pool.Exec(ctx, `DELETE FROM "HotItem" WHERE source=$1 AND "isMock"=true`, source)
	return err
}

func (p *Postgres) ClusterReplace(ctx context.Context, clusters []JobCluster) error {
	tx, err := p.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `UPDATE "HotItem" SET "clusterId"=NULL`); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM "TopicCluster"`); err != nil {
		return err
	}
	for _, c := range clusters {
		id := newCUIDish()
		var sumArg any
		if !c.IsSensitive && c.Summary != "" {
			sumArg = c.Summary
		}
		if _, err := tx.Exec(ctx, `INSERT INTO "TopicCluster"(id,title,summary,sources,heat,"isSensitive") VALUES($1,$2,$3,$4,$5,$6)`, id, c.Title, sumArg, c.Sources, c.Heat, c.IsSensitive); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE "HotItem" SET "clusterId"=$2 WHERE id=ANY($1)`, c.MemberIDs, id); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

func (p *Postgres) WatchCompetitors(ctx context.Context, workspaceID string) ([]JobCompetitor, error) {
	rows, err := p.Pool.Query(ctx, `SELECT c.id,c.platform,c.handle,c.name FROM "WatchlistItem" w JOIN "CompetitorAccount" c ON c.id=w."competitorId" WHERE w."workspaceId"=$1`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []JobCompetitor
	for rows.Next() {
		var c JobCompetitor
		if err := rows.Scan(&c.ID, &c.Platform, &c.Handle, &c.Name); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (p *Postgres) UpsertCrawled(ctx context.Context, competitorID string, posts []JobPost) (int, error) {
	n := 0
	for _, post := range posts {
		metricsJSON := "{}"
		if post.HasMetrics {
			b, _ := json.Marshal(post.Metrics)
			metricsJSON = string(b)
		}
		views := post.Metrics["views"]
		hot := views / 20000
		var id string
		err := p.Pool.QueryRow(ctx, `INSERT INTO "CrawledPost"(id,"competitorId",platform,"platformItemId",title,summary,url,"publishedAt",metrics,"hotScore") VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)
			ON CONFLICT (platform,"platformItemId") DO UPDATE SET metrics=$9,"hotScore"=$10 RETURNING id`,
			newCUIDish(), competitorID, post.Platform, post.PlatformItemID, post.Title, post.Summary, post.URL, post.PublishedAt, metricsJSON, hot).Scan(&id)
		if err != nil {
			return n, err
		}
		if post.HasMetrics {
			if _, err := p.Pool.Exec(ctx, `INSERT INTO "PostMetricSnapshot"(id,"postId",metrics,source) VALUES($1,$2,$3,'server')`, newCUIDish(), id, metricsJSON); err != nil {
				return n, err
			}
		}
		n++
	}
	return n, nil
}

func (p *Postgres) TouchCompetitor(ctx context.Context, id string) error {
	_, err := p.Pool.Exec(ctx, `UPDATE "CompetitorAccount" SET "lastCrawledAt"=now() WHERE id=$1`, id)
	return err
}

const jobPublishCols = `r.id,r."accountId",a."workspaceId",w."tenantId",r.platform,r.title,r."platformItemId",r."publishedAt",r.metrics,a.handle,w."automationConfig",r."topicId",r."fromRecommend"`

func scanJobPublish(rows interface {
	Next() bool
	Scan(...any) error
}, withSnaps bool) ([]JobPublish, error) {
	var out []JobPublish
	for rows.Next() {
		var r JobPublish
		var title, item, topic *string
		if err := rows.Scan(&r.ID, &r.AccountID, &r.WorkspaceID, &r.TenantID, &r.Platform, &title, &item, &r.PublishedAt, &r.Metrics, &r.Handle, &r.AutomationConfig, &topic, &r.FromRecommend); err != nil {
			return nil, err
		}
		if title != nil {
			r.Title = *title
		}
		if item != nil {
			r.PlatformItemID, r.HasItemID = *item, true
		}
		if topic != nil {
			r.TopicID = *topic
		}
		out = append(out, r)
	}
	return out, nil
}

const jobPublishFrom = ` FROM "PublishRecord" r JOIN "CreatorAccount" a ON a.id=r."accountId" JOIN "Workspace" w ON w.id=a."workspaceId"`

func (p *Postgres) PublishForBackfill(ctx context.Context, oldest time.Time) ([]JobPublish, error) {
	rows, err := p.Pool.Query(ctx, `SELECT `+jobPublishCols+jobPublishFrom+` WHERE r."platformItemId" IS NOT NULL AND r."publishedAt">=$1 AND a."workspaceId"<>$2`, oldest, DemoWorkspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out, err := scanJobPublish(rows, false)
	if err != nil {
		return nil, err
	}
	for i := range out {
		srows, serr := p.Pool.Query(ctx, `SELECT milestone FROM "PerformanceSnapshot" WHERE "publishId"=$1 AND milestone IS NOT NULL`, out[i].ID)
		if serr != nil {
			return nil, serr
		}
		for srows.Next() {
			var m string
			_ = srows.Scan(&m)
			out[i].SnapshotMilestones = append(out[i].SnapshotMilestones, m)
		}
		srows.Close()
	}
	return out, nil
}

func (p *Postgres) AddSnapshot(ctx context.Context, publishID, metrics, source, milestone string) error {
	_, err := p.Pool.Exec(ctx, `INSERT INTO "PerformanceSnapshot"(id,"publishId",metrics,source,milestone) VALUES($1,$2,$3,$4,$5)`, newCUIDish(), publishID, metrics, source, milestone)
	return err
}

func (p *Postgres) UpdatePublishMetrics(ctx context.Context, id, metrics string) error {
	_, err := p.Pool.Exec(ctx, `UPDATE "PublishRecord" SET metrics=$2 WHERE id=$1`, id, metrics)
	return err
}

func (p *Postgres) MemoriesByWorkspace(ctx context.Context, workspaceID string) ([]JobMemory, error) {
	rows, err := p.Pool.Query(ctx, `SELECT id,"workspaceId","accountId",type,content,confidence,"hitCount",active,"updatedAt" FROM "MemoryEntry" WHERE "workspaceId"=$1`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []JobMemory
	for rows.Next() {
		var m JobMemory
		if err := rows.Scan(&m.ID, &m.WorkspaceID, &m.AccountID, &m.Type, &m.Content, &m.Confidence, &m.HitCount, &m.Active, &m.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (p *Postgres) UpdateMemory(ctx context.Context, id string, hitCount int, confidence float64, active bool) error {
	_, err := p.Pool.Exec(ctx, `UPDATE "MemoryEntry" SET "hitCount"=$2,confidence=$3,active=$4 WHERE id=$1`, id, hitCount, confidence, active)
	return err
}

func (p *Postgres) DeleteMemories(ctx context.Context, ids []string) error {
	_, err := p.Pool.Exec(ctx, `DELETE FROM "MemoryEntry" WHERE id=ANY($1)`, ids)
	return err
}

func (p *Postgres) EnabledIntegrations(ctx context.Context) ([]JobIntegration, error) {
	rows, err := p.Pool.Query(ctx, `SELECT id,"workspaceId",provider,"pushSchedule","pushEvents","webhookUrl","inboundKey" FROM "BotIntegration" WHERE enabled=true AND "workspaceId"<>$1`, DemoWorkspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []JobIntegration
	for rows.Next() {
		var b JobIntegration
		if err := rows.Scan(&b.ID, &b.WorkspaceID, &b.Provider, &b.PushSchedule, &b.PushEvents, &b.WebhookURL, &b.InboundKey); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

func (p *Postgres) TopicsByAccount(ctx context.Context, accountID string) ([]JobTopic, error) {
	rows, err := p.Pool.Query(ctx, `SELECT id,"accountId",title,angle,"sourceType",queue,state,"totalScore",COALESCE("windowHint",''),COALESCE(evidence,''),mocked FROM "TopicIdea" WHERE "accountId"=$1 ORDER BY "totalScore" DESC`, accountID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []JobTopic
	for rows.Next() {
		var t JobTopic
		if err := rows.Scan(&t.ID, &t.AccountID, &t.Title, &t.Angle, &t.SourceType, &t.Queue, &t.State, &t.TotalScore, &t.WindowHint, &t.Evidence, &t.Mocked); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (p *Postgres) CreateJobTopics(ctx context.Context, rs []JobTopic) (int, error) {
	n := 0
	for _, t := range rs {
		if _, err := p.Pool.Exec(ctx, `INSERT INTO "TopicIdea"(id,"accountId",title,angle,"totalScore","sourceType",queue,state,evidence,"windowHint",mocked) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)`,
			newCUIDish(), t.AccountID, t.Title, t.Angle, t.TotalScore, t.SourceType, t.Queue, t.State, t.Evidence, t.WindowHint, t.Mocked); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

func (p *Postgres) ClearRecommendations(ctx context.Context, accountID string) error {
	_, err := p.Pool.Exec(ctx, `DELETE FROM "TopicIdea" WHERE "accountId"=$1 AND state IN ('candidate','recommended') AND queue<>'evergreen'`, accountID)
	return err
}

func (p *Postgres) ReviewCandidates(ctx context.Context, from, to time.Time) ([]JobPublish, error) {
	rows, err := p.Pool.Query(ctx, `SELECT `+jobPublishCols+jobPublishFrom+` WHERE r."publishedAt">=$1 AND r."publishedAt"<=$2 AND r."topicId" IS NOT NULL AND a."workspaceId"<>$3 ORDER BY r."publishedAt" DESC LIMIT 200`, from, to, DemoWorkspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out, err := scanJobPublish(rows, false)
	if err != nil {
		return nil, err
	}
	for i := range out {
		var c int
		_ = p.Pool.QueryRow(ctx, `SELECT count(*) FROM "PerformanceSnapshot" WHERE "publishId"=$1`, out[i].ID).Scan(&c)
		out[i].SnapshotCount = c
	}
	return out, nil
}

func (p *Postgres) ReviewExists(ctx context.Context, accountID, kind, refID, period string) (bool, error) {
	var c int
	err := p.Pool.QueryRow(ctx, `SELECT count(*) FROM "ReviewReport" WHERE "accountId"=$1 AND kind=$2 AND COALESCE("refId",'')=$3 AND COALESCE(period,'')=$4`, accountID, kind, refID, period).Scan(&c)
	return c > 0, err
}

func (p *Postgres) CreateReview(ctx context.Context, accountID, kind, refID, period, content string, mocked bool) error {
	var ref, per any
	if refID != "" {
		ref = refID
	}
	if period != "" {
		per = period
	}
	_, err := p.Pool.Exec(ctx, `INSERT INTO "ReviewReport"(id,"accountId",kind,"refId",period,content,mocked) VALUES($1,$2,$3,$4,$5,$6,$7)`, newCUIDish(), accountID, kind, ref, per, content, mocked)
	return err
}

func (p *Postgres) PublishByAccountSince(ctx context.Context, accountID string, since time.Time) ([]JobPublish, error) {
	rows, err := p.Pool.Query(ctx, `SELECT `+jobPublishCols+jobPublishFrom+` WHERE r."accountId"=$1 AND r."publishedAt">=$2`, accountID, since)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanJobPublish(rows, false)
}

func (p *Postgres) HasCollector(ctx context.Context, workspaceID string) (bool, error) {
	var tok *string
	err := p.Pool.QueryRow(ctx, `SELECT "ingestToken" FROM "Workspace" WHERE id=$1`, workspaceID).Scan(&tok)
	if err != nil {
		return false, err
	}
	return tok != nil && *tok != "", nil
}
