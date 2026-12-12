package store

import (
	"context"
	"time"
)

// ResolveSession 与 TS getMemberByToken 同口径：token -> AuthSession(未过期) -> Member -> Tenant 最早工作区 -> 账号(preferred 优先)。
func (p *Postgres) ResolveSession(ctx context.Context, token, preferredAccountID string) (*Session, error) {
	if token == "" {
		return nil, nil
	}
	var s Session
	var expiresAt time.Time
	err := p.Pool.QueryRow(ctx, `SELECT m.id, m."tenantId", COALESCE(m.name,''), COALESCE(m.role,''),
		CASE WHEN t.plan NOT IN ('free','enterprise') AND t."planExpiresAt" IS NOT NULL AND t."planExpiresAt" <= now() THEN 'free' ELSE COALESCE(t.plan,'free') END,
		COALESCE(m."accountId",''), s."expiresAt"
		FROM "AuthSession" s JOIN "Member" m ON m.id=s."memberId" JOIN "Tenant" t ON t.id=m."tenantId"
		WHERE s.token=$1 AND s."expiresAt">now() AND (m.status IS NULL OR m.status='active') AND COALESCE(t.status,'active')='active'`, token).
		Scan(&s.MemberID, &s.TenantID, &s.MemberName, &s.Role, &s.Plan, &s.PlatformUID, &expiresAt)
	if err != nil {
		return nil, nil
	}
	// 滑动续期（对位 TS getMemberByToken）：剩余不足一半时延长到满额；演示租户除外（短命体验会话不续）。
	if s.TenantID != DemoTenantID && time.Until(expiresAt) < SessionTTL/2 {
		_, _ = p.Pool.Exec(ctx, `UPDATE "AuthSession" SET "expiresAt"=$2 WHERE token=$1`, token, time.Now().Add(SessionTTL))
	}
	return p.hydrateSessionWorkspace(ctx, &s, preferredAccountID)
}

// ResolveSessionByAccountID 供云磁平台 Bearer JWT 鉴权复用同一份活跃成员/租户状态、工作区与有效套餐口径。
func (p *Postgres) ResolveSessionByAccountID(ctx context.Context, accountID, preferredAccountID string) (*Session, error) {
	if accountID == "" {
		return nil, nil
	}
	var s Session
	err := p.Pool.QueryRow(ctx, `SELECT m.id, m."tenantId", COALESCE(m.name,''), COALESCE(m.role,''),
		CASE WHEN t.plan NOT IN ('free','enterprise') AND t."planExpiresAt" IS NOT NULL AND t."planExpiresAt" <= now() THEN 'free' ELSE COALESCE(t.plan,'free') END,
		COALESCE(m."accountId",'')
		FROM "Member" m JOIN "Tenant" t ON t.id=m."tenantId"
		WHERE m."accountId"=$1 AND (m.status IS NULL OR m.status='active') AND COALESCE(t.status,'active')='active' LIMIT 1`, accountID).
		Scan(&s.MemberID, &s.TenantID, &s.MemberName, &s.Role, &s.Plan, &s.PlatformUID)
	if err != nil {
		return nil, nil
	}
	return p.hydrateSessionWorkspace(ctx, &s, preferredAccountID)
}

func (p *Postgres) hydrateSessionWorkspace(ctx context.Context, s *Session, preferredAccountID string) (*Session, error) {
	if err := p.Pool.QueryRow(ctx, `SELECT id FROM "Workspace" WHERE "tenantId"=$1 ORDER BY "createdAt" ASC LIMIT 1`, s.TenantID).Scan(&s.WorkspaceID); err != nil {
		return nil, nil
	}
	if preferredAccountID != "" {
		var acc string
		if err := p.Pool.QueryRow(ctx, `SELECT id FROM "CreatorAccount" WHERE id=$1 AND "workspaceId"=$2`, preferredAccountID, s.WorkspaceID).Scan(&acc); err == nil {
			s.AccountID = acc
			return s, nil
		}
	}
	_ = p.Pool.QueryRow(ctx, `SELECT id FROM "CreatorAccount" WHERE "workspaceId"=$1 ORDER BY "createdAt" ASC LIMIT 1`, s.WorkspaceID).Scan(&s.AccountID)
	return s, nil
}
func (p *Postgres) ListNotifications(ctx context.Context, workspaceID, memberID string, take int) ([]Notification, int, error) {
	rows, err := p.Pool.Query(ctx, `SELECT id,kind,title,body,link,read,"createdAt" FROM "Notification" WHERE "workspaceId"=$1 AND ("memberId" IS NULL OR "memberId"=$2) ORDER BY "createdAt" DESC LIMIT $3`, workspaceID, memberID, take)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var out []Notification
	for rows.Next() {
		var n Notification
		if err := rows.Scan(&n.ID, &n.Kind, &n.Title, &n.Body, &n.Link, &n.Read, &n.CreatedAt); err != nil {
			return nil, 0, err
		}
		out = append(out, n)
	}
	var unread int
	_ = p.Pool.QueryRow(ctx, `SELECT count(*) FROM "Notification" WHERE "workspaceId"=$1 AND read=false AND ("memberId" IS NULL OR "memberId"=$2)`, workspaceID, memberID).Scan(&unread)
	return out, unread, rows.Err()
}
func (p *Postgres) MarkNotificationsRead(ctx context.Context, workspaceID string, id *string) error {
	if id != nil {
		_, err := p.Pool.Exec(ctx, `UPDATE "Notification" SET read=true WHERE id=$1 AND "workspaceId"=$2`, *id, workspaceID)
		return err
	}
	_, err := p.Pool.Exec(ctx, `UPDATE "Notification" SET read=true WHERE "workspaceId"=$1 AND read=false`, workspaceID)
	return err
}
