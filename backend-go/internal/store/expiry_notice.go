package store

// plan_expiry_notice 数据面（轮26 补线）：到期窗口租户扫描 + 已发阶段查询。
// 口径逐条对 TS lib/jobs/handlers.ts plan_expiry_notice：plan 非 free、排除演示租户、
// planExpiresAt 落 [lower, upper] 窗口内，连同其全部工作区 id 一并带出。

import (
	"context"
	"time"
)

// ExpiryTenantRow 到期窗口内一个租户（store 层形状，jobs 层在 worker 组装时转换）。
type ExpiryTenantRow struct {
	ID           string
	Plan         string
	ExpiresAt    time.Time
	WorkspaceIDs []string
}

// ExpiryTenantsInWindow 扫到期窗口内租户（PG 实现；演示租户只读展台不提醒）。
func (p *Postgres) ExpiryTenantsInWindow(ctx context.Context, lower, upper time.Time) ([]ExpiryTenantRow, error) {
	rows, err := p.Pool.Query(ctx, `SELECT id, COALESCE(plan,'free'), "planExpiresAt" FROM "Tenant"
		WHERE COALESCE(plan,'free') <> 'free' AND id <> $1 AND "planExpiresAt" >= $2 AND "planExpiresAt" <= $3
		ORDER BY "planExpiresAt" ASC`, DemoTenantID, lower, upper)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ExpiryTenantRow
	for rows.Next() {
		var r ExpiryTenantRow
		if err := rows.Scan(&r.ID, &r.Plan, &r.ExpiresAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range out {
		wrows, err := p.Pool.Query(ctx, `SELECT id FROM "Workspace" WHERE "tenantId"=$1 ORDER BY id`, out[i].ID)
		if err != nil {
			return nil, err
		}
		for wrows.Next() {
			var id string
			if err := wrows.Scan(&id); err != nil {
				wrows.Close()
				return nil, err
			}
			out[i].WorkspaceIDs = append(out[i].WorkspaceIDs, id)
		}
		wrows.Close()
		if err := wrows.Err(); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// SentNotificationRefIDs 查一组工作区内某 kind、refId 以 prefix 开头的已发通知 refId（同周期同档去重用）。
func (p *Postgres) SentNotificationRefIDs(ctx context.Context, workspaceIDs []string, kind, prefix string) ([]string, error) {
	if len(workspaceIDs) == 0 {
		return nil, nil
	}
	rows, err := p.Pool.Query(ctx, `SELECT "refId" FROM "Notification"
		WHERE "workspaceId" = ANY($1) AND kind = $2 AND "refId" LIKE $3`, workspaceIDs, kind, prefix+"%")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var ref string
		if err := rows.Scan(&ref); err != nil {
			return nil, err
		}
		out = append(out, ref)
	}
	return out, rows.Err()
}
