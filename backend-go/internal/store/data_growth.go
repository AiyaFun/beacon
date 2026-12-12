package store

import (
	"context"
	"sort"
)

// 增长/粉丝曲线数据面（轮13 组2-③）：AccountDailyStat 序列（逻辑日字符串）。
// 对 followerSeries(accountId, platform, 90) + loadSelfGrowth 的账号级取数。

type DailyStatRow struct {
	Platform, Date string
	Followers      *int64
	FollowerDelta  *int64
	Views          *int64
}

type DataGrowthStore interface {
	AccountDailyStats(ctx context.Context, accountID, sinceDate string) ([]DailyStatRow, error)
	FollowerSeries(ctx context.Context, accountID, platform string, take int) ([]DailyStatRow, error)
}

func (p *Postgres) AccountDailyStats(ctx context.Context, accountID, sinceDate string) ([]DailyStatRow, error) {
	rows, err := p.Pool.Query(ctx, `SELECT platform,date,followers,"followerDelta",views FROM "AccountDailyStat" WHERE "accountId"=$1 AND date>=$2 ORDER BY date ASC`, accountID, sinceDate)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []DailyStatRow
	for rows.Next() {
		var r DailyStatRow
		if err := rows.Scan(&r.Platform, &r.Date, &r.Followers, &r.FollowerDelta, &r.Views); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (p *Postgres) FollowerSeries(ctx context.Context, accountID, platform string, take int) ([]DailyStatRow, error) {
	rows, err := p.Pool.Query(ctx, `SELECT platform,date,followers,"followerDelta",views FROM "AccountDailyStat" WHERE "accountId"=$1 AND platform=$2 ORDER BY date DESC LIMIT $3`, accountID, platform, take)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []DailyStatRow
	for rows.Next() {
		var r DailyStatRow
		if err := rows.Scan(&r.Platform, &r.Date, &r.Followers, &r.FollowerDelta, &r.Views); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	// TS：desc 取 limit 后 reverse 成升序
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out, rows.Err()
}

func (m *Memory) AccountDailyStats(_ context.Context, accountID, sinceDate string) ([]DailyStatRow, error) {
	var out []DailyStatRow
	for _, r := range m.DailyStats {
		if r.AccountID == accountID && r.Date >= sinceDate {
			out = append(out, memDailyToRow(r))
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Date < out[j].Date })
	return out, nil
}

func memDailyToRow(r MemDailyStat) DailyStatRow {
	row := DailyStatRow{Platform: r.Platform, Date: r.Date}
	if r.Followers != nil {
		v := int64(*r.Followers)
		row.Followers = &v
	}
	return row
}

func (m *Memory) FollowerSeries(_ context.Context, accountID, platform string, take int) ([]DailyStatRow, error) {
	var out []DailyStatRow
	for _, r := range m.DailyStats {
		if r.AccountID == accountID && r.Platform == platform {
			out = append(out, memDailyToRow(r))
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Date > out[j].Date })
	if len(out) > take {
		out = out[:take]
	}
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out, nil
}
