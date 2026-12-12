package store

import (
	"context"
)

// topics 作战卡补充数据面（轮14-⑤）：废弃稿计数（W-4 已标 abandoned）。
// 竞对作品复用轮8 battle 的 BattleRivalPosts（SmallReadStore，同题口径唯一源），不另开查询。

type TopicsBattleStore interface {
	AbandonedDraftCount(ctx context.Context, accountID string) (int, error)
}

func (p *Postgres) AbandonedDraftCount(ctx context.Context, accountID string) (int, error) {
	var n int
	err := p.Pool.QueryRow(ctx, `SELECT count(*) FROM "Draft" WHERE "accountId"=$1 AND status='abandoned'`, accountID).Scan(&n)
	return n, err
}

func (m *Memory) AbandonedDraftCount(_ context.Context, accountID string) (int, error) {
	n := 0
	for _, d := range m.Drafts {
		if d.AccountID == accountID && d.Status == "abandoned" {
			n++
		}
	}
	return n, nil
}
