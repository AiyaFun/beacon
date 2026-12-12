package store

import (
	"context"
)

func (p *Postgres) CreateNotification(ctx context.Context, row NotificationRow, once bool) error {
	if once && row.RefID != nil {
		var n int
		if err := p.Pool.QueryRow(ctx, `SELECT count(*) FROM "Notification" WHERE "workspaceId"=$1 AND kind=$2 AND "refId"=$3`, row.WorkspaceID, row.Kind, *row.RefID).Scan(&n); err == nil && n > 0 {
			return nil
		}
	}
	if row.ID == "" {
		row.ID = agentStepID()
	}
	_, err := p.Pool.Exec(ctx, `INSERT INTO "Notification" (id,"workspaceId","accountId","memberId",kind,"refId",title,body,link) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`,
		row.ID, row.WorkspaceID, row.AccountID, row.MemberID, row.Kind, row.RefID, row.Title, row.Body, row.Link)
	return err
}

// CreateNotification 内存实现（组装核查补缺）：once 按 (workspace,kind,refId) 去重，口径同 PG。
func (m *Memory) CreateNotification(_ context.Context, row NotificationRow, once bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if once && row.RefID != nil {
		if m.notifyOnce == nil {
			m.notifyOnce = map[string]bool{}
		}
		key := row.WorkspaceID + "|" + row.Kind + "|" + *row.RefID
		if m.notifyOnce[key] {
			return nil
		}
		m.notifyOnce[key] = true
	}
	if row.ID == "" {
		row.ID = agentStepID()
	}
	m.Notifications = append(m.Notifications, Notification{ID: row.ID, Kind: row.Kind, Title: row.Title, Body: row.Body, Link: row.Link, CreatedAt: row.CreatedAt})
	return nil
}
