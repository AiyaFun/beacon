package store

import (
	"context"
	"encoding/json"
	"time"
)

// ops 写面（轮13）：每个写动作与审计同事务落账（对 lib/ops/admin.ts 的
// logAdminAction 口径：actor/action/targetType/targetId/targetLabel/detail；
// TS 是动作后顺序写审计、失败只记日志，本轮按派工口径收紧为同事务——
// 审计写不进去动作也不生效，合成断言按此验）。缓存失效在 Go 侧无对应缓存层，
// 读面直查库天然一致（plan/config 缓存未迁，见文档标注）。

type OpsAuditEntry struct {
	ActorMemberID, ActorName, Action, TargetType, TargetID, TargetLabel, Detail string
}

type OpsTenantFull struct {
	ID, Name, Plan, Status string
	PlanExpiresAt          *time.Time
	SuspendReason          *string
}

type OpsMemberFull struct {
	ID, Name, TenantID, Status string
	Phone, Email               *string
	PlatformAdmin              bool
}

type OpsWriteStore interface {
	OpsTenantFull(ctx context.Context, tenantID string) (*OpsTenantFull, error)
	OpsMemberFull(ctx context.Context, memberID string) (*OpsMemberFull, error)
	OpsTenantPlanTx(ctx context.Context, tenantID, plan string, expires *time.Time, audit OpsAuditEntry) error
	OpsTenantStatusTx(ctx context.Context, tenantID, status string, reason *string, audit OpsAuditEntry) error
	OpsMemberAdminTx(ctx context.Context, memberID string, value bool, audit OpsAuditEntry) error
	OpsProviderCreateTx(ctx context.Context, label, vendor, baseURL, apiKeyEnc, model, region string, audit OpsAuditEntry) (string, error)
	OpsProviderDeleteTx(ctx context.Context, id string, audit OpsAuditEntry) error
	OpsProviderToggleTx(ctx context.Context, id string, enabled, isDefault *bool, audit OpsAuditEntry) error
	OpsProviderRoutingTx(ctx context.Context, fn, providerID string, audit OpsAuditEntry) error
	OpsSettingTx(ctx context.Context, key, value string, audit OpsAuditEntry) error
	OpsActivateRuleTx(ctx context.Context, ruleID, reviewedBy string, audit OpsAuditEntry) (bool, error)
	OpsRollbackRuleTx(ctx context.Context, platform, field, reviewedBy string, audit OpsAuditEntry) (bool, error)
	OpsIgnoreIncident(ctx context.Context, incidentID string) (bool, error)
}

func auditInsert(exec func(ctx context.Context, sql string, args ...any) error, ctx context.Context, a OpsAuditEntry) error {
	return exec(ctx, `INSERT INTO "AdminAuditLog" (id,"actorMemberId","actorName",action,"targetType","targetId","targetLabel",detail) VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`,
		newCUIDish(), a.ActorMemberID, a.ActorName, a.Action, a.TargetType, a.TargetID, a.TargetLabel, a.Detail)
}

// ── Postgres（同事务）──

func (p *Postgres) OpsTenantFull(ctx context.Context, tenantID string) (*OpsTenantFull, error) {
	var t OpsTenantFull
	err := p.Pool.QueryRow(ctx, `SELECT id,name,plan,status,"planExpiresAt","suspendReason" FROM "Tenant" WHERE id=$1`, tenantID).
		Scan(&t.ID, &t.Name, &t.Plan, &t.Status, &t.PlanExpiresAt, &t.SuspendReason)
	if err != nil {
		return nil, nil
	}
	return &t, nil
}

func (p *Postgres) OpsMemberFull(ctx context.Context, memberID string) (*OpsMemberFull, error) {
	var m OpsMemberFull
	err := p.Pool.QueryRow(ctx, `SELECT id,name,"tenantId",status,phone,email,"platformAdmin" FROM "Member" WHERE id=$1`, memberID).
		Scan(&m.ID, &m.Name, &m.TenantID, &m.Status, &m.Phone, &m.Email, &m.PlatformAdmin)
	if err != nil {
		return nil, nil
	}
	return &m, nil
}

func (p *Postgres) inTx(ctx context.Context, fn func(exec func(context.Context, string, ...any) error) error) error {
	tx, err := p.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	exec := func(c context.Context, sql string, args ...any) error {
		_, e := tx.Exec(c, sql, args...)
		return e
	}
	if err := fn(exec); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (p *Postgres) OpsTenantPlanTx(ctx context.Context, tenantID, plan string, expires *time.Time, audit OpsAuditEntry) error {
	return p.inTx(ctx, func(exec func(context.Context, string, ...any) error) error {
		if err := exec(ctx, `UPDATE "Tenant" SET plan=$2,"planExpiresAt"=$3 WHERE id=$1`, tenantID, plan, expires); err != nil {
			return err
		}
		return auditInsert(exec, ctx, audit)
	})
}

func (p *Postgres) OpsTenantStatusTx(ctx context.Context, tenantID, status string, reason *string, audit OpsAuditEntry) error {
	return p.inTx(ctx, func(exec func(context.Context, string, ...any) error) error {
		if err := exec(ctx, `UPDATE "Tenant" SET status=$2,"suspendReason"=$3 WHERE id=$1`, tenantID, status, reason); err != nil {
			return err
		}
		return auditInsert(exec, ctx, audit)
	})
}

func (p *Postgres) OpsMemberAdminTx(ctx context.Context, memberID string, value bool, audit OpsAuditEntry) error {
	return p.inTx(ctx, func(exec func(context.Context, string, ...any) error) error {
		if err := exec(ctx, `UPDATE "Member" SET "platformAdmin"=$2 WHERE id=$1`, memberID, value); err != nil {
			return err
		}
		return auditInsert(exec, ctx, audit)
	})
}

func (p *Postgres) OpsProviderCreateTx(ctx context.Context, label, vendor, baseURL, apiKeyEnc, model, region string, audit OpsAuditEntry) (string, error) {
	id := newCUIDish()
	err := p.inTx(ctx, func(exec func(context.Context, string, ...any) error) error {
		if err := exec(ctx, `INSERT INTO "PlatformProvider" (id,label,vendor,"baseUrl","apiKeyEnc",model,region) VALUES ($1,$2,$3,$4,$5,$6,$7)`, id, label, vendor, baseURL, apiKeyEnc, model, region); err != nil {
			return err
		}
		audit.TargetID = label // TS 口径：create 的 targetId 记 label
		return auditInsert(exec, ctx, audit)
	})
	return id, err
}

func (p *Postgres) OpsProviderDeleteTx(ctx context.Context, id string, audit OpsAuditEntry) error {
	return p.inTx(ctx, func(exec func(context.Context, string, ...any) error) error {
		if err := exec(ctx, `DELETE FROM "PlatformProvider" WHERE id=$1`, id); err != nil {
			return err
		}
		return auditInsert(exec, ctx, audit)
	})
}

func (p *Postgres) OpsProviderToggleTx(ctx context.Context, id string, enabled, isDefault *bool, audit OpsAuditEntry) error {
	return p.inTx(ctx, func(exec func(context.Context, string, ...any) error) error {
		if isDefault != nil && *isDefault {
			if err := exec(ctx, `UPDATE "PlatformProvider" SET "isDefault"=false WHERE "isDefault"=true`); err != nil {
				return err
			}
		}
		if enabled != nil {
			if err := exec(ctx, `UPDATE "PlatformProvider" SET enabled=$2 WHERE id=$1`, id, *enabled); err != nil {
				return err
			}
		}
		if isDefault != nil {
			if err := exec(ctx, `UPDATE "PlatformProvider" SET "isDefault"=$2 WHERE id=$1`, id, *isDefault); err != nil {
				return err
			}
		}
		return auditInsert(exec, ctx, audit)
	})
}

func (p *Postgres) OpsProviderRoutingTx(ctx context.Context, fn, providerID string, audit OpsAuditEntry) error {
	providers, err := p.OpsProviders(ctx)
	if err != nil {
		return err
	}
	return p.inTx(ctx, func(exec func(context.Context, string, ...any) error) error {
		for _, pr := range providers {
			routing := map[string]string{}
			_ = json.Unmarshal([]byte(pr.Routing), &routing)
			if providerID != "" && pr.ID == providerID {
				routing[fn] = pr.ID
			} else {
				delete(routing, fn)
			}
			b, _ := json.Marshal(routing)
			if err := exec(ctx, `UPDATE "PlatformProvider" SET routing=$2 WHERE id=$1`, pr.ID, string(b)); err != nil {
				return err
			}
		}
		return auditInsert(exec, ctx, audit)
	})
}

func (p *Postgres) OpsSettingTx(ctx context.Context, key, value string, audit OpsAuditEntry) error {
	return p.inTx(ctx, func(exec func(context.Context, string, ...any) error) error {
		if err := exec(ctx, `INSERT INTO "PlatformSetting" (key,value) VALUES ($1,$2) ON CONFLICT (key) DO UPDATE SET value=EXCLUDED.value`, key, value); err != nil {
			return err
		}
		return auditInsert(exec, ctx, audit)
	})
}

func (p *Postgres) OpsActivateRuleTx(ctx context.Context, ruleID, reviewedBy string, audit OpsAuditEntry) (bool, error) {
	rule, err := p.ruleByID(ctx, ruleID)
	if err != nil || rule == nil {
		return false, err
	}
	if rule.Status == "active" {
		return true, nil // 已生效幂等（TS 同口径，且不重复写审计）
	}
	err = p.inTx(ctx, func(exec func(context.Context, string, ...any) error) error {
		if err := exec(ctx, `UPDATE "ParserRule" SET status='retired' WHERE platform=$1 AND field=$2 AND status='active'`, rule.Platform, rule.Field); err != nil {
			return err
		}
		if err := exec(ctx, `UPDATE "ParserRule" SET status='active',"reviewedBy"=$2 WHERE id=$1`, ruleID, reviewedBy); err != nil {
			return err
		}
		if rule.IncidentID != nil && *rule.IncidentID != "" {
			_ = exec(ctx, `UPDATE "ParserIncident" SET status='resolved' WHERE id=$1`, *rule.IncidentID)
		}
		return auditInsert(exec, ctx, audit)
	})
	return err == nil, err
}

func (p *Postgres) ruleByID(ctx context.Context, id string) (*OpsRuleRow, error) {
	var r OpsRuleRow
	err := p.Pool.QueryRow(ctx, `SELECT id,platform,field,selectors,anchors,status,version,"hitRate",source,note,"incidentId","reviewedBy","createdAt" FROM "ParserRule" WHERE id=$1`, id).
		Scan(&r.ID, &r.Platform, &r.Field, &r.Selectors, &r.Anchors, &r.Status, &r.Version, &r.HitRate, &r.Source, &r.Note, &r.IncidentID, &r.ReviewedBy, &r.CreatedAt)
	if err != nil {
		return nil, nil
	}
	return &r, nil
}

func (p *Postgres) OpsRollbackRuleTx(ctx context.Context, platform, field, reviewedBy string, audit OpsAuditEntry) (bool, error) {
	var curID string
	var curVer int
	err := p.Pool.QueryRow(ctx, `SELECT id,version FROM "ParserRule" WHERE platform=$1 AND field=$2 AND status='active'`, platform, field).Scan(&curID, &curVer)
	if err != nil {
		return false, nil
	}
	err = p.inTx(ctx, func(exec func(context.Context, string, ...any) error) error {
		if err := exec(ctx, `UPDATE "ParserRule" SET status='retired',"reviewedBy"=$2 WHERE id=$1`, curID, reviewedBy); err != nil {
			return err
		}
		// 上一版重新点亮（没有上一版就只是退掉）
		if err := exec(ctx, `UPDATE "ParserRule" SET status='active',"reviewedBy"=$3 WHERE id=(SELECT id FROM "ParserRule" WHERE platform=$1 AND field=$2 AND status='retired' AND version<$4 ORDER BY version DESC LIMIT 1)`, platform, field, reviewedBy, curVer); err != nil {
			return err
		}
		return auditInsert(exec, ctx, audit)
	})
	return err == nil, err
}

func (p *Postgres) OpsIgnoreIncident(ctx context.Context, incidentID string) (bool, error) {
	tag, err := p.Pool.Exec(ctx, `UPDATE "ParserIncident" SET status='ignored' WHERE id=$1`, incidentID)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, nil
}

// ── Memory（同语义，审计追加 OpsAuditSeed 供断言）──

func (m *Memory) memAudit(a OpsAuditEntry) {
	m.OpsAuditSeed = append(m.OpsAuditSeed, OpsAuditRow{
		ID: newCUIDish(), ActorMemberID: a.ActorMemberID, ActorName: a.ActorName, Action: a.Action,
		TargetType: a.TargetType, TargetID: a.TargetID, TargetLabel: a.TargetLabel, Detail: a.Detail, CreatedAt: time.Now(),
	})
}

func (m *Memory) OpsTenantFull(_ context.Context, tenantID string) (*OpsTenantFull, error) {
	for _, t := range m.OpsTenantsSeed {
		if t.ID == tenantID {
			return &OpsTenantFull{ID: t.ID, Name: t.Name, Plan: t.Plan, Status: t.Status, PlanExpiresAt: t.PlanExpiresAt}, nil
		}
	}
	return nil, nil
}

func (m *Memory) OpsMemberFull(_ context.Context, memberID string) (*OpsMemberFull, error) {
	for _, mb := range m.OpsMembers {
		if mb.ID == memberID {
			return &OpsMemberFull{ID: mb.ID, Name: mb.Name, TenantID: mb.TenantID, Status: mb.Status, Phone: mb.Phone, Email: mb.Email, PlatformAdmin: mb.PlatformAdmin}, nil
		}
	}
	return nil, nil
}

func (m *Memory) OpsTenantPlanTx(_ context.Context, tenantID, plan string, expires *time.Time, audit OpsAuditEntry) error {
	for i := range m.OpsTenantsSeed {
		if m.OpsTenantsSeed[i].ID == tenantID {
			m.OpsTenantsSeed[i].Plan = plan
			m.OpsTenantsSeed[i].PlanExpiresAt = expires
		}
	}
	m.memAudit(audit)
	return nil
}

func (m *Memory) OpsTenantStatusTx(_ context.Context, tenantID, status string, reason *string, audit OpsAuditEntry) error {
	for i := range m.OpsTenantsSeed {
		if m.OpsTenantsSeed[i].ID == tenantID {
			m.OpsTenantsSeed[i].Status = status
		}
	}
	m.memAudit(audit)
	return nil
}

func (m *Memory) OpsMemberAdminTx(_ context.Context, memberID string, value bool, audit OpsAuditEntry) error {
	for i := range m.OpsMembers {
		if m.OpsMembers[i].ID == memberID {
			m.OpsMembers[i].PlatformAdmin = value
		}
	}
	m.memAudit(audit)
	return nil
}

func (m *Memory) OpsProviderCreateTx(_ context.Context, label, vendor, baseURL, apiKeyEnc, model, region string, audit OpsAuditEntry) (string, error) {
	id := newCUIDish()
	m.OpsProvidersSeed = append(m.OpsProvidersSeed, OpsProviderRow{ID: id, Label: label, Vendor: vendor, BaseURL: baseURL, Model: model, Region: region, Routing: "{}", Enabled: true, HasKey: apiKeyEnc != "", CreatedAt: time.Now()})
	audit.TargetID = label
	m.memAudit(audit)
	return id, nil
}

func (m *Memory) OpsProviderDeleteTx(_ context.Context, id string, audit OpsAuditEntry) error {
	for i := range m.OpsProvidersSeed {
		if m.OpsProvidersSeed[i].ID == id {
			m.OpsProvidersSeed = append(m.OpsProvidersSeed[:i], m.OpsProvidersSeed[i+1:]...)
			break
		}
	}
	m.memAudit(audit)
	return nil
}

func (m *Memory) OpsProviderToggleTx(_ context.Context, id string, enabled, isDefault *bool, audit OpsAuditEntry) error {
	if isDefault != nil && *isDefault {
		for i := range m.OpsProvidersSeed {
			m.OpsProvidersSeed[i].IsDefault = false
		}
	}
	for i := range m.OpsProvidersSeed {
		if m.OpsProvidersSeed[i].ID == id {
			if enabled != nil {
				m.OpsProvidersSeed[i].Enabled = *enabled
			}
			if isDefault != nil {
				m.OpsProvidersSeed[i].IsDefault = *isDefault
			}
		}
	}
	m.memAudit(audit)
	return nil
}

func (m *Memory) OpsProviderRoutingTx(_ context.Context, fn, providerID string, audit OpsAuditEntry) error {
	for i := range m.OpsProvidersSeed {
		routing := map[string]string{}
		_ = json.Unmarshal([]byte(m.OpsProvidersSeed[i].Routing), &routing)
		if providerID != "" && m.OpsProvidersSeed[i].ID == providerID {
			routing[fn] = providerID
		} else {
			delete(routing, fn)
		}
		b, _ := json.Marshal(routing)
		m.OpsProvidersSeed[i].Routing = string(b)
	}
	m.memAudit(audit)
	return nil
}

func (m *Memory) OpsSettingTx(_ context.Context, key, value string, audit OpsAuditEntry) error {
	if m.OpsSettings == nil {
		m.OpsSettings = map[string]string{}
	}
	m.OpsSettings[key] = value
	m.memAudit(audit)
	return nil
}

func (m *Memory) OpsActivateRuleTx(_ context.Context, ruleID, reviewedBy string, audit OpsAuditEntry) (bool, error) {
	idx := -1
	for i := range m.OpsRulesSeed {
		if m.OpsRulesSeed[i].ID == ruleID {
			idx = i
		}
	}
	if idx < 0 {
		return false, nil
	}
	rule := m.OpsRulesSeed[idx]
	if rule.Status == "active" {
		return true, nil
	}
	for i := range m.OpsRulesSeed {
		if m.OpsRulesSeed[i].Platform == rule.Platform && m.OpsRulesSeed[i].Field == rule.Field && m.OpsRulesSeed[i].Status == "active" {
			m.OpsRulesSeed[i].Status = "retired"
		}
	}
	m.OpsRulesSeed[idx].Status = "active"
	m.OpsRulesSeed[idx].ReviewedBy = &reviewedBy
	m.memAudit(audit)
	return true, nil
}

func (m *Memory) OpsRollbackRuleTx(_ context.Context, platform, field, reviewedBy string, audit OpsAuditEntry) (bool, error) {
	cur := -1
	for i := range m.OpsRulesSeed {
		if m.OpsRulesSeed[i].Platform == platform && m.OpsRulesSeed[i].Field == field && m.OpsRulesSeed[i].Status == "active" {
			cur = i
		}
	}
	if cur < 0 {
		return false, nil
	}
	curVer := m.OpsRulesSeed[cur].Version
	m.OpsRulesSeed[cur].Status = "retired"
	m.OpsRulesSeed[cur].ReviewedBy = &reviewedBy
	prev := -1
	for i := range m.OpsRulesSeed {
		if m.OpsRulesSeed[i].Platform == platform && m.OpsRulesSeed[i].Field == field && m.OpsRulesSeed[i].Status == "retired" && m.OpsRulesSeed[i].Version < curVer {
			if prev < 0 || m.OpsRulesSeed[i].Version > m.OpsRulesSeed[prev].Version {
				prev = i
			}
		}
	}
	if prev >= 0 {
		m.OpsRulesSeed[prev].Status = "active"
		m.OpsRulesSeed[prev].ReviewedBy = &reviewedBy
	}
	m.memAudit(audit)
	return true, nil
}

func (m *Memory) OpsIgnoreIncident(_ context.Context, incidentID string) (bool, error) {
	for i := range m.ParserIncidents {
		if m.ParserIncidents[i].ID == incidentID {
			m.ParserIncidents[i].Status = "ignored"
			return true, nil
		}
	}
	return false, nil
}
