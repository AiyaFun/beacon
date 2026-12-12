package store

import "context"

// 与 TS releaseExpiredLeases/expire 同口径: claimed 租约到期且 attempts>=3 判死，否则放回 pending；pending 过 expiresAt 判 expired。
func (p *Postgres) ReleaseExpiredTasks(ctx context.Context) (int, int, int, error) {
	tag1, err := p.Pool.Exec(ctx, `UPDATE "BrowserTask" SET status='failed',error='执行器领走后一直没交回结果，已试 3 次，不再重试',"claimedBy"=NULL,"claimedAt"=NULL,"leaseUntil"=NULL,"updatedAt"=now() WHERE status='claimed' AND "leaseUntil"<now() AND attempts>=3`)
	if err != nil {
		return 0, 0, 0, err
	}
	tag2, err := p.Pool.Exec(ctx, `UPDATE "BrowserTask" SET status='pending',"claimedBy"=NULL,"claimedAt"=NULL,"leaseUntil"=NULL,"updatedAt"=now() WHERE status='claimed' AND "leaseUntil"<now() AND attempts<3`)
	if err != nil {
		return 0, 0, 0, err
	}
	tag3, err := p.Pool.Exec(ctx, `UPDATE "BrowserTask" SET status='expired',"updatedAt"=now() WHERE status='pending' AND "expiresAt"<now()`)
	if err != nil {
		return 0, 0, 0, err
	}
	return int(tag2.RowsAffected()), int(tag3.RowsAffected()), int(tag1.RowsAffected()), nil
}
