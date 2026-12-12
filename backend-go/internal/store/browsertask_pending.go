package store

import (
	"context"
	"encoding/json"
)

// PendingBrowserTask 查同工作区同 kind+payload 的 pending/claimed 任务（防双跑闸，
// 对位 TS enqueueBrowserTask 的 sameWork 复用）。payload 比较走 JSON 归一后逐字比，
// 不依赖 jsonb 文本格式。找不到返回 ""。
func (p *Postgres) PendingBrowserTask(ctx context.Context, ws, kind string, payload map[string]any) (string, error) {
	want, _ := json.Marshal(payload)
	rows, err := p.Pool.Query(ctx, `SELECT id,payload::text FROM "BrowserTask" WHERE "workspaceId"=$1 AND kind=$2 AND status IN ('pending','claimed') ORDER BY "createdAt" DESC LIMIT 20`, ws, kind)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	for rows.Next() {
		var id, pj string
		if err := rows.Scan(&id, &pj); err != nil {
			return "", err
		}
		var m map[string]any
		if json.Unmarshal([]byte(pj), &m) == nil {
			got, _ := json.Marshal(m)
			if string(got) == string(want) {
				return id, nil
			}
		}
	}
	return "", rows.Err()
}

func (m *Memory) PendingBrowserTask(_ context.Context, ws, kind string, payload map[string]any) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	want, _ := json.Marshal(payload)
	for id, t := range m.Tasks {
		if t.WorkspaceID != ws || t.Kind != kind {
			continue
		}
		if t.Status != "pending" && t.Status != "claimed" {
			continue
		}
		if t.Payload == string(want) {
			return id, nil
		}
	}
	return "", nil
}
