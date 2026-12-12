package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

func (p *Postgres) ListMembers(ctx context.Context, tenantID string) ([]MemberRecord, error) {
	rows, err := p.Pool.Query(ctx, `SELECT id,"tenantId",COALESCE(name,''),phone,COALESCE(role,''),COALESCE(status,'active'),"createdAt" FROM "Member" WHERE "tenantId"=$1 ORDER BY "createdAt" ASC`, tenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []MemberRecord
	for rows.Next() {
		var m MemberRecord
		if err := rows.Scan(&m.ID, &m.TenantID, &m.Name, &m.Phone, &m.Role, &m.Status, &m.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (p *Postgres) ListPendingInvites(ctx context.Context, tenantID string) ([]InviteRecord, error) {
	rows, err := p.Pool.Query(ctx, `SELECT id,"tenantId",phone,role,token,"invitedBy",status,"expiresAt","createdAt" FROM "Invite" WHERE "tenantId"=$1 AND status='pending' ORDER BY "createdAt" DESC`, tenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []InviteRecord
	for rows.Next() {
		var v InviteRecord
		if err := rows.Scan(&v.ID, &v.TenantID, &v.Phone, &v.Role, &v.Token, &v.InvitedBy, &v.Status, &v.ExpiresAt, &v.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (p *Postgres) ExpirePendingInvites(ctx context.Context, tenantID string) error {
	_, err := p.Pool.Exec(ctx, `UPDATE "Invite" SET status='expired' WHERE "tenantId"=$1 AND status='pending' AND "expiresAt"<now()`, tenantID)
	return err
}

func (p *Postgres) FindMemberByPhone(ctx context.Context, phone string) (*MemberRecord, error) {
	var m MemberRecord
	err := p.Pool.QueryRow(ctx, `SELECT id,"tenantId",COALESCE(name,''),phone,COALESCE(role,''),COALESCE(status,'active'),"createdAt" FROM "Member" WHERE phone=$1`, phone).Scan(&m.ID, &m.TenantID, &m.Name, &m.Phone, &m.Role, &m.Status, &m.CreatedAt)
	if err != nil {
		return nil, nil
	}
	return &m, nil
}

func (p *Postgres) FindPendingInviteByPhone(ctx context.Context, tenantID, phone string) (*InviteRecord, error) {
	var v InviteRecord
	err := p.Pool.QueryRow(ctx, `SELECT id,"tenantId",phone,role,token,"invitedBy",status,"expiresAt","createdAt" FROM "Invite" WHERE "tenantId"=$1 AND phone=$2 AND status='pending' AND "expiresAt">now() LIMIT 1`, tenantID, phone).Scan(&v.ID, &v.TenantID, &v.Phone, &v.Role, &v.Token, &v.InvitedBy, &v.Status, &v.ExpiresAt, &v.CreatedAt)
	if err != nil {
		return nil, nil
	}
	return &v, nil
}

func (p *Postgres) CreateInvite(ctx context.Context, inv InviteRecord) error {
	id := inv.ID
	if id == "" {
		id = newCUIDish()
	}
	_, err := p.Pool.Exec(ctx, `INSERT INTO "Invite"(id,"tenantId",phone,role,token,"invitedBy",status,"expiresAt") VALUES($1,$2,$3,$4,$5,$6,'pending',$7)`, id, inv.TenantID, inv.Phone, inv.Role, inv.Token, inv.InvitedBy, inv.ExpiresAt)
	return err
}

func (p *Postgres) RevokeInvite(ctx context.Context, tenantID, id string) (bool, error) {
	tag, err := p.Pool.Exec(ctx, `UPDATE "Invite" SET status='revoked' WHERE id=$1 AND "tenantId"=$2 AND status='pending'`, id, tenantID)
	return tag.RowsAffected() > 0, err
}

func (p *Postgres) GetMember(ctx context.Context, tenantID, memberID string) (*MemberRecord, error) {
	var m MemberRecord
	err := p.Pool.QueryRow(ctx, `SELECT id,"tenantId",COALESCE(name,''),phone,COALESCE(role,''),COALESCE(status,'active'),"createdAt" FROM "Member" WHERE id=$1 AND "tenantId"=$2`, memberID, tenantID).Scan(&m.ID, &m.TenantID, &m.Name, &m.Phone, &m.Role, &m.Status, &m.CreatedAt)
	if err != nil {
		return nil, nil
	}
	return &m, nil
}

func (p *Postgres) UpdateMemberRole(ctx context.Context, memberID, role string) error {
	_, err := p.Pool.Exec(ctx, `UPDATE "Member" SET role=$2 WHERE id=$1`, memberID, role)
	return err
}

func (p *Postgres) UpdateMemberStatus(ctx context.Context, memberID, status string) error {
	tx, err := p.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `UPDATE "Member" SET status=$2 WHERE id=$1`, memberID, status); err != nil {
		return err
	}
	if status == "suspended" {
		if _, err := tx.Exec(ctx, `DELETE FROM "AuthSession" WHERE "memberId"=$1`, memberID); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

func (p *Postgres) DeleteMember(ctx context.Context, memberID string) error {
	_, err := p.Pool.Exec(ctx, `DELETE FROM "Member" WHERE id=$1`, memberID)
	return err
}

func (p *Postgres) CreateLoginTicket(ctx context.Context, memberID, ticket string, expiresAt time.Time) error {
	_, err := p.Pool.Exec(ctx, `INSERT INTO "VerificationCode"(id,phone,code,purpose,"expiresAt") VALUES($1,$2,$3,'local-login',$4)`, newCUIDish(), "local-login:"+memberID, ticket, expiresAt)
	return err
}

func (p *Postgres) FindMemberByAccountID(ctx context.Context, accountID string) (*MemberRecord, error) {
	var m MemberRecord
	err := p.Pool.QueryRow(ctx, `SELECT id,"tenantId",COALESCE(name,''),phone,COALESCE(role,''),COALESCE(status,'active'),"createdAt","accountId" FROM "Member" WHERE "accountId"=$1`, accountID).Scan(&m.ID, &m.TenantID, &m.Name, &m.Phone, &m.Role, &m.Status, &m.CreatedAt, &m.AccountID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	return &m, nil
}

func (p *Postgres) FindMemberByWechatOpenID(ctx context.Context, openID string) (*MemberRecord, error) {
	var m MemberRecord
	err := p.Pool.QueryRow(ctx, `SELECT id,"tenantId",COALESCE(name,''),phone,COALESCE(role,''),COALESCE(status,'active'),"createdAt","accountId" FROM "Member" WHERE "wechatOpenId"=$1`, openID).Scan(&m.ID, &m.TenantID, &m.Name, &m.Phone, &m.Role, &m.Status, &m.CreatedAt, &m.AccountID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	return &m, nil
}

func (p *Postgres) SetMemberAccountID(ctx context.Context, memberID, accountID string) error {
	_, err := p.Pool.Exec(ctx, `UPDATE "Member" SET "accountId"=$2 WHERE id=$1 AND ("accountId" IS NULL OR "accountId"='')`, memberID, accountID)
	return err
}

func (p *Postgres) UpdateTenantPlanByAccountID(ctx context.Context, accountID, plan string, expiresAt *time.Time) error {
	m, err := p.FindMemberByAccountID(ctx, accountID)
	if err != nil || m == nil {
		return err
	}
	// 仅租户 owner 的活跃成员权益可变更租户套餐，防止受邀 viewer/editor 个人权益到期误降级整个团队租户。
	if m.Role != "owner" || (m.Status != "" && m.Status != "active") {
		return nil
	}
	_, err = p.Pool.Exec(ctx, `UPDATE "Tenant" SET plan=$2, "planExpiresAt"=$3 WHERE id=$1`, m.TenantID, plan, expiresAt)
	return err
}

func (p *Postgres) DeleteMemberByAccountID(ctx context.Context, accountID string) error {
	tx, err := p.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var memberID string
	err = tx.QueryRow(ctx, `SELECT id FROM "Member" WHERE "accountId"=$1`, accountID).Scan(&memberID)
	if err == nil && memberID != "" {
		_, _ = tx.Exec(ctx, `DELETE FROM "AuthSession" WHERE "memberId"=$1`, memberID)
		_, _ = tx.Exec(ctx, `DELETE FROM "Member" WHERE id=$1`, memberID)
	}
	return tx.Commit(ctx)
}

func (p *Postgres) MergeMembersByAccountID(ctx context.Context, absorbedUID, targetUID string) error {
	tx, err := p.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	// 找到两个账号对应的 memberId
	var absorbedID, targetID string
	_ = tx.QueryRow(ctx, `SELECT id FROM "Member" WHERE "accountId"=$1`, absorbedUID).Scan(&absorbedID)
	_ = tx.QueryRow(ctx, `SELECT id FROM "Member" WHERE "accountId"=$1`, targetUID).Scan(&targetID)
	if absorbedID != "" {
		// 删除旧会话
		_, _ = tx.Exec(ctx, `DELETE FROM "AuthSession" WHERE "memberId"=$1`, absorbedID)
		// 如果 target 已存在，删除 absorbed member；如果 target 尚无 member，把 absorbed 转为 target
		if targetID != "" {
			_, _ = tx.Exec(ctx, `DELETE FROM "Member" WHERE id=$1`, absorbedID)
		} else {
			_, _ = tx.Exec(ctx, `UPDATE "Member" SET "accountId"=$1 WHERE id=$2`, targetUID, absorbedID)
		}
	}
	return tx.Commit(ctx)
}

func (p *Postgres) CreateMemberWithAccountID(ctx context.Context, tenantID, name string, phone, accountID *string, role string) (*MemberRecord, error) {
	if role == "" {
		role = "owner"
	}
	id := newCUIDish()
	now := time.Now()
	// 新用户注册（tenantID 为空或历史占位 "default"）时，同事务创建独立 Tenant + Workspace + 默认 CreatorAccount，避免跨租户串号及外键失败。
	if tenantID == "" || tenantID == "default" {
		tx, err := p.Pool.Begin(ctx)
		if err != nil {
			return nil, err
		}
		defer tx.Rollback(ctx)
		tid, wsID, accID := newCUIDish(), newCUIDish(), newCUIDish()
		tenantName := name + " 的工作室"
		if name == "" {
			tenantName = "我的工作室"
		}
		if _, err := tx.Exec(ctx, `INSERT INTO "Tenant"(id,name,plan,"planExpiresAt","updatedAt") VALUES($1,$2,'trial',$3,$4)`,
			tid, tenantName, now.Add(TrialDays*24*time.Hour), now); err != nil {
			return nil, err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO "Workspace"(id,"tenantId",name) VALUES($1,$2,'主工作区')`, wsID, tid); err != nil {
			return nil, err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO "Member"(id,"tenantId",name,phone,"accountId",role,status,"createdAt") VALUES($1,$2,$3,$4,$5,$6,'active',$7)`,
			id, tid, name, phone, accountID, role, now); err != nil {
			return nil, err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO "CreatorAccount"(id,"workspaceId",name,platform,"personaCard","styleFingerprint","updatedAt") VALUES($1,$2,'我的账号','multi',$3,'{"voice":[],"format":[],"topic":[]}',$4)`,
			accID, wsID, emptyPersonaJSON, now); err != nil {
			return nil, err
		}
		if err := tx.Commit(ctx); err != nil {
			return nil, err
		}
		return &MemberRecord{
			ID:        id,
			TenantID:  tid,
			Name:      name,
			Phone:     phone,
			AccountID: accountID,
			Role:      role,
			Status:    "active",
			CreatedAt: now,
		}, nil
	}
	_, err := p.Pool.Exec(ctx, `INSERT INTO "Member"(id,"tenantId",name,phone,"accountId",role,status,"createdAt") VALUES($1,$2,$3,$4,$5,$6,'active',$7)`, id, tenantID, name, phone, accountID, role, now)
	if err != nil {
		return nil, err
	}
	return &MemberRecord{
		ID:        id,
		TenantID:  tenantID,
		Name:      name,
		Phone:     phone,
		AccountID: accountID,
		Role:      role,
		Status:    "active",
		CreatedAt: now,
	}, nil
}

