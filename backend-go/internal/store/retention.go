package store

// 保留期兑现（purge_retention）的数据面：对位 lib/legal/retention.ts 的 sweepRetention
// 各步 SQL 口径（全库扫描，不按工作区）。步间隔离在 jobs 层（单步失败不连坐）。

import (
	"context"
	"time"
)

// RetentionSteps 每步一个方法，返回影响条数。
type RetentionSteps interface {
	PurgeReaderComments(ctx context.Context, cutoff time.Time) (int, error)
	PurgeCovers(ctx context.Context, cutoff time.Time) (int, error)
	PruneQuestions(ctx context.Context, staleCutoff, purgeCutoff time.Time) (archived, deleted int, err error)
	PurgeOrphanedLlmLogs(ctx context.Context, cutoff time.Time) (int, error)
	CancelStaleQueued(ctx context.Context, cutoff time.Time) (int, error)
	PurgeRunLogs(ctx context.Context, cutoff time.Time) (agentRuns, workflowRuns int, err error)
	ExpireBrowserTasks(ctx context.Context, now time.Time) (int, error)
	PurgeBrowserTasks(ctx context.Context, cutoff time.Time) (int, error)
	PurgeParserScreenshots(ctx context.Context, cutoff time.Time) (int, error)
	PurgeScrapeRecords(ctx context.Context, cutoff time.Time) (int, error)
	PurgeCrawlerHits(ctx context.Context, dayCutoff string) (int, error)
	PurgeCitations(ctx context.Context, cutoff time.Time) (int, error)
	PurgeAccountDeletions(ctx context.Context, cutoff time.Time) (int, error)
}
