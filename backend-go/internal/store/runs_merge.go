package store

import (
	"context"
	"sort"
)

// runs_merge 数据面（轮12 组4）：采集台账全 scope 取数（listRuns 不按 scope 分）。
// 其余四类复用既有读面（AgentRunStore/SmallReadStore/PublishReadStore/AgentData）。

type RunsMergeStore interface {
	CollectionRunsAll(ctx context.Context, workspaceID string, take int) ([]CollectionRunRow, error)
}

func (p *Postgres) CollectionRunsAll(ctx context.Context, workspaceID string, take int) ([]CollectionRunRow, error) {
	rows, err := p.Pool.Query(ctx, `SELECT "workspaceId",scope,platform,"targetName",channel,"ranAt","coveredFrom","coveredTo",items,created,updated,note FROM "CollectionRun" WHERE "workspaceId"=$1 ORDER BY "ranAt" DESC LIMIT $2`, workspaceID, take)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []CollectionRunRow
	for rows.Next() {
		var r CollectionRunRow
		if err := rows.Scan(&r.WorkspaceID, &r.Scope, &r.Platform, &r.TargetName, &r.Channel, &r.RanAt, &r.CoveredFrom, &r.CoveredTo, &r.Items, &r.Created, &r.Updated, &r.Note); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (m *Memory) CollectionRunsAll(_ context.Context, workspaceID string, take int) ([]CollectionRunRow, error) {
	var out []CollectionRunRow
	for _, r := range m.CollectionRuns {
		if r.WorkspaceID == workspaceID {
			out = append(out, r)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].RanAt.After(out[j].RanAt) })
	if len(out) > take {
		out = out[:take]
	}
	return out, nil
}
