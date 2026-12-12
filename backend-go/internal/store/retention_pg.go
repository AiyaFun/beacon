package store

import (
	"context"
	"time"
)

func (p *Postgres) execCount(ctx context.Context, q string, args ...any) (int, error) {
	tag, err := p.Pool.Exec(ctx, q, args...)
	if err != nil {
		return 0, err
	}
	return int(tag.RowsAffected()), nil
}

func (p *Postgres) PurgeReaderComments(ctx context.Context, cutoff time.Time) (int, error) {
	return p.execCount(ctx, `DELETE FROM "ReaderComment" WHERE "collectedAt"<$1`, cutoff)
}

func (p *Postgres) PurgeCovers(ctx context.Context, cutoff time.Time) (int, error) {
	// 生成类封面到期删（钉住的不删），并把草稿的封面引用摘掉（与 TS 两步一致）。
	ids := []string{}
	rows, err := p.Pool.Query(ctx, `SELECT id FROM "MediaAsset" WHERE kind IN ('cover','illustration') AND pinned=false AND "createdAt"<$1 LIMIT 5000`, cutoff)
	if err != nil {
		return 0, err
	}
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			ids = append(ids, id)
		}
	}
	rows.Close()
	if len(ids) == 0 {
		return 0, nil
	}
	n, err := p.execCount(ctx, `DELETE FROM "MediaAsset" WHERE id=ANY($1)`, ids)
	if err != nil {
		return 0, err
	}
	_, _ = p.Pool.Exec(ctx, `UPDATE "Draft" SET "coverAssetId"=NULL WHERE "coverAssetId"=ANY($1)`, ids)
	return n, nil
}

func (p *Postgres) PruneQuestions(ctx context.Context, staleCutoff, purgeCutoff time.Time) (int, int, error) {
	a, err := p.execCount(ctx, `UPDATE "InspirationItem" SET state='archived' WHERE source IN ('comment','rival-comment') AND state='open' AND "lastAskedAt"<$1`, staleCutoff)
	if err != nil {
		return 0, 0, err
	}
	d, err := p.execCount(ctx, `DELETE FROM "InspirationItem" WHERE source IN ('comment','rival-comment') AND state='archived' AND "lastAskedAt"<$1`, purgeCutoff)
	return a, d, err
}

func (p *Postgres) PurgeOrphanedLlmLogs(ctx context.Context, cutoff time.Time) (int, error) {
	return p.execCount(ctx, `DELETE FROM "LlmCallLog" WHERE "tenantId" IS NULL AND "createdAt"<$1`, cutoff)
}

func (p *Postgres) CancelStaleQueued(ctx context.Context, cutoff time.Time) (int, error) {
	return p.execCount(ctx, `UPDATE "AgentRun" SET status='cancelled', error='排队太久没有轮上，已自动取消——请重新派一次。' WHERE status='queued' AND "updatedAt"<$1`, cutoff)
}

func (p *Postgres) PurgeRunLogs(ctx context.Context, cutoff time.Time) (int, int, error) {
	a, err := p.execCount(ctx, `DELETE FROM "AgentRun" WHERE "updatedAt"<$1 AND status IN ('done','failed','cancelled')`, cutoff)
	if err != nil {
		return 0, 0, err
	}
	w, err := p.execCount(ctx, `DELETE FROM "WorkflowRun" WHERE "updatedAt"<$1 AND status IN ('done','failed','cancelled')`, cutoff)
	return a, w, err
}

func (p *Postgres) ExpireBrowserTasks(ctx context.Context, now time.Time) (int, error) {
	return p.execCount(ctx, `UPDATE "BrowserTask" SET status='expired' WHERE status='pending' AND "expiresAt"<$1`, now)
}

func (p *Postgres) PurgeBrowserTasks(ctx context.Context, cutoff time.Time) (int, error) {
	return p.execCount(ctx, `DELETE FROM "BrowserTask" WHERE "updatedAt"<$1 AND status IN ('done','failed','expired','cancelled')`, cutoff)
}

func (p *Postgres) PurgeParserScreenshots(ctx context.Context, cutoff time.Time) (int, error) {
	return p.execCount(ctx, `UPDATE "ParserIncident" SET screenshot='' WHERE screenshot<>'' AND "updatedAt"<$1`, cutoff)
}

func (p *Postgres) PurgeScrapeRecords(ctx context.Context, cutoff time.Time) (int, error) {
	return p.execCount(ctx, `DELETE FROM "ScrapeRecord" WHERE "capturedAt"<$1`, cutoff)
}

func (p *Postgres) PurgeCrawlerHits(ctx context.Context, dayCutoff string) (int, error) {
	return p.execCount(ctx, `DELETE FROM "AiCrawlerHit" WHERE day<$1`, dayCutoff)
}

func (p *Postgres) PurgeCitations(ctx context.Context, cutoff time.Time) (int, error) {
	return p.execCount(ctx, `DELETE FROM "AiCitation" WHERE "capturedAt"<$1`, cutoff)
}

func (p *Postgres) PurgeAccountDeletions(ctx context.Context, cutoff time.Time) (int, error) {
	return p.execCount(ctx, `DELETE FROM "AccountDeletion" WHERE "deletedAt"<$1`, cutoff)
}
