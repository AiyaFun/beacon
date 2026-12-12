package store

import (
	"context"
	"encoding/json"
	"time"
)

// CreateBrowserTask 入队一条浏览器任务（origin=api/user/agent；48h 过期）。
// 返回 (id, recentlyDoneResult, error)：30 分钟内同 kind+payload 已 done 时不新建，如实回旧结果防假排队。
func (m *Memory) CreateBrowserTask(_ context.Context, ws, kind string, payload map[string]any, origin string) (string, string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	id := agentStepID()
	now := time.Now()
	pj, _ := json.Marshal(payload)
	m.Tasks[id] = BrowserTask{ID: id, Kind: kind, Status: "pending", Origin: origin, CreatedAt: now, UpdatedAt: now, ExpiresAt: now.Add(48 * time.Hour), WorkspaceID: ws, Payload: string(pj)}
	return id, "", nil
}

func (p *Postgres) CreateBrowserTask(ctx context.Context, ws, kind string, payload map[string]any, origin string) (string, string, error) {
	pj, _ := json.Marshal(payload)
	// 冷却复用：30 分钟内同 kind+payload 已 done → 回旧 id（与 TS recentlyDone 口径一致方向）。
	var oldID, oldRes string
	err := p.Pool.QueryRow(ctx, `SELECT id,COALESCE(result,'') FROM "BrowserTask" WHERE "workspaceId"=$1 AND kind=$2 AND payload=$3 AND status='done' AND "updatedAt">now()-interval '30 minutes' ORDER BY "updatedAt" DESC LIMIT 1`, ws, kind, string(pj)).Scan(&oldID, &oldRes)
	if err == nil && oldID != "" {
		return oldID, oldRes, nil
	}
	id := newCUIDish()
	_, err = p.Pool.Exec(ctx, `INSERT INTO "BrowserTask"(id,"workspaceId",kind,payload,status,origin,"expiresAt","createdAt","updatedAt") VALUES($1,$2,$3,$4,'pending',$5,now()+interval '48 hours',now(),now())`, id, ws, kind, string(pj), origin)
	return id, "", err
}
