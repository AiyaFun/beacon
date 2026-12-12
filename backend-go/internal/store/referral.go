package store

// referral 归因（轮23-1③）：对位 lib/growth/referral.ts applyReferral。
// 新租户注册带邀请码 → 双方各 +7 天（extendPlan 口径）、ReferralGrant 落账（invitee 唯一挡重复）、
// referredBy 写入、邀请方站内通知、funnel invite_accept。任何失败只回 ok:false 不挡注册（调用方同口径）。

import (
	"context"
	"strconv"
	"strings"
	"time"
)

const (
	ReferralDays        = 7
	ReferralMonthlyCap  = 20
	referralAlphabet    = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	referralCodeLen     = 8
	lifetimeHorizonDays = 50 * 365
)

type ReferralResult struct {
	OK              bool
	Reason          string
	InviterTenantID string
	InviteeDays     int
	InviterDays     int
}

type ReferralGrantRow struct {
	InviterTenantID string
	InviteeTenantID string
	Days            int
	CreatedAt       time.Time
}

type ReferralStore interface {
	ApplyReferral(ctx context.Context, inviteeTenantID, rawCode string, now time.Time) (ReferralResult, error)
}

// NormalizeReferralCode 对位 TS：字母表内 8 位（去 0/O/1/I）， trim+大写；形状不对回空。
func NormalizeReferralCode(x string) string {
	s := strings.ToUpper(strings.TrimSpace(x))
	if len(s) != referralCodeLen {
		return ""
	}
	for _, c := range s {
		if !strings.ContainsRune(referralAlphabet, c) {
			return ""
		}
	}
	return s
}

// extendPlanGo 对位 extendPlan：返回 (plan, expires, 给了几天, skip 原因)。
func extendPlanGo(plan string, exp *time.Time, days int, now time.Time) (string, *time.Time, bool) {
	p := plan
	if p == "" {
		p = "free"
	}
	if p == "enterprise" {
		return p, exp, false
	}
	if p != "free" && exp == nil {
		return p, exp, false
	}
	if exp != nil && exp.Sub(now) > lifetimeHorizonDays*24*time.Hour {
		return p, exp, false
	}
	eff := p
	if p != "free" && exp != nil && !exp.After(now) {
		eff = "free"
	}
	if eff == "free" {
		t := now.Add(time.Duration(days) * 24 * time.Hour)
		return "trial", &t, true
	}
	t := exp.Add(time.Duration(days) * 24 * time.Hour)
	return p, &t, true
}

func referralNotifyTitleBody(inviterDays int, skipReason string) (string, string) {
	if inviterDays > 0 {
		return "有人凭你的邀请码注册了，标准版 +" + strconv.Itoa(ReferralDays) + " 天",
			"到期日已顺延 " + strconv.Itoa(ReferralDays) + " 天。继续邀请：每位新创作者双方各得 " + strconv.Itoa(ReferralDays) + " 天（每月最多 " + strconv.Itoa(ReferralMonthlyCap) + " 次）。"
	}
	return "有人凭你的邀请码注册了", skipReason + "。这一笔已记入邀请记录。"
}

// ── Postgres ──

func (p *Postgres) ApplyReferral(ctx context.Context, inviteeTenantID, rawCode string, now time.Time) (ReferralResult, error) {
	code := NormalizeReferralCode(rawCode)
	if code == "" {
		return ReferralResult{Reason: "邀请码形状不对"}, nil
	}
	var inviterID, invPlan, invStatus string
	var invExp *time.Time
	err := p.Pool.QueryRow(ctx, `SELECT id,COALESCE(plan,'free'),"planExpiresAt",COALESCE(status,'active') FROM "Tenant" WHERE "referralCode"=$1`, code).Scan(&inviterID, &invPlan, &invExp, &invStatus)
	if err != nil {
		return ReferralResult{Reason: "邀请码不存在"}, nil
	}
	if inviterID == inviteeTenantID {
		return ReferralResult{Reason: "不能邀请自己"}, nil
	}
	if invStatus != "active" {
		return ReferralResult{Reason: "邀请方账号已停用"}, nil
	}
	var recent int
	_ = p.Pool.QueryRow(ctx, `SELECT count(*) FROM "ReferralGrant" WHERE "inviterTenantId"=$1 AND "createdAt">=$2`, inviterID, now.Add(-30*24*time.Hour)).Scan(&recent)
	if recent >= ReferralMonthlyCap {
		return ReferralResult{Reason: "邀请方本月已达上限"}, nil
	}
	if _, err := p.Pool.Exec(ctx, `INSERT INTO "ReferralGrant"(id,"inviterTenantId","inviteeTenantId",days,"createdAt") VALUES($1,$2,$3,$4,$5)`,
		newCUIDish(), inviterID, inviteeTenantID, ReferralDays, now); err != nil {
		return ReferralResult{Reason: "该租户已领过邀请奖励"}, nil
	}
	var eePlan string
	var eeExp *time.Time
	_ = p.Pool.QueryRow(ctx, `SELECT COALESCE(plan,'free'),"planExpiresAt" FROM "Tenant" WHERE id=$1`, inviteeTenantID).Scan(&eePlan, &eeExp)
	res := ReferralResult{OK: true, InviterTenantID: inviterID}
	if np, ne, gave := extendPlanGo(eePlan, eeExp, ReferralDays, now); gave {
		_, _ = p.Pool.Exec(ctx, `UPDATE "Tenant" SET plan=$2,"planExpiresAt"=$3,"referredBy"=$4 WHERE id=$1`, inviteeTenantID, np, ne, inviterID)
		res.InviteeDays = ReferralDays
	} else {
		_, _ = p.Pool.Exec(ctx, `UPDATE "Tenant" SET "referredBy"=$2 WHERE id=$1`, inviteeTenantID, inviterID)
	}
	skipReason := ""
	if np, ne, gave := extendPlanGo(invPlan, invExp, ReferralDays, now); gave {
		_, _ = p.Pool.Exec(ctx, `UPDATE "Tenant" SET plan=$2,"planExpiresAt"=$3 WHERE id=$1`, inviterID, np, ne)
		res.InviterDays = ReferralDays
	} else {
		skipReason = "该档位不叠加邀请天数"
	}
	var wsID string
	if err := p.Pool.QueryRow(ctx, `SELECT id FROM "Workspace" WHERE "tenantId"=$1 ORDER BY "createdAt" ASC LIMIT 1`, inviterID).Scan(&wsID); err == nil && wsID != "" {
		title, body := referralNotifyTitleBody(res.InviterDays, skipReason)
		ref := "referral:" + inviteeTenantID
		link := "/billing"
		_ = p.CreateNotification(ctx, NotificationRow{WorkspaceID: wsID, Kind: "system", RefID: &ref, Title: title, Body: body, Link: &link}, true)
	}
	day := now.In(time.FixedZone("CST", 8*3600)).Format("2006-01-02")
	meta := inviterID
	if len(meta) > 12 {
		meta = meta[:12]
	}
	_, _ = p.Pool.Exec(ctx, `INSERT INTO "FunnelEvent"(id,name,path,meta,"tenantId",day) VALUES($1,'invite_accept','',$2,$3,$4)`, newCUIDish(), meta, inviteeTenantID, day)
	return res, nil
}

// ── Memory ──

func (m *Memory) ApplyReferral(_ context.Context, inviteeTenantID, rawCode string, now time.Time) (ReferralResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	code := NormalizeReferralCode(rawCode)
	if code == "" {
		return ReferralResult{Reason: "邀请码形状不对"}, nil
	}
	if m.ReferralCodes == nil {
		m.ReferralCodes = map[string]string{}
	}
	if m.ReferredBy == nil {
		m.ReferredBy = map[string]string{}
	}
	inviterID := ""
	for tid, c := range m.ReferralCodes {
		if c == code {
			inviterID = tid
			break
		}
	}
	if inviterID == "" {
		return ReferralResult{Reason: "邀请码不存在"}, nil
	}
	if inviterID == inviteeTenantID {
		return ReferralResult{Reason: "不能邀请自己"}, nil
	}
	recent := 0
	for _, g := range m.ReferralGrants {
		if g.InviteeTenantID == inviteeTenantID {
			return ReferralResult{Reason: "该租户已领过邀请奖励"}, nil
		}
		if g.InviterTenantID == inviterID && now.Sub(g.CreatedAt) < 30*24*time.Hour {
			recent++
		}
	}
	if recent >= ReferralMonthlyCap {
		return ReferralResult{Reason: "邀请方本月已达上限"}, nil
	}
	m.ReferralGrants = append(m.ReferralGrants, ReferralGrantRow{InviterTenantID: inviterID, InviteeTenantID: inviteeTenantID, Days: ReferralDays, CreatedAt: now})
	res := ReferralResult{OK: true, InviterTenantID: inviterID}
	planOf := func(tid string) (string, *time.Time) {
		if s, ok := m.TenantPlanSeed[tid]; ok {
			return s.Plan, s.ExpiresAt
		}
		return "free", nil
	}
	setPlan := func(tid, plan string, exp *time.Time) {
		if m.TenantPlanSeed == nil {
			m.TenantPlanSeed = map[string]struct {
				Plan      string
				ExpiresAt *time.Time
			}{}
		}
		m.TenantPlanSeed[tid] = struct {
			Plan      string
			ExpiresAt *time.Time
		}{Plan: plan, ExpiresAt: exp}
	}
	ep, ee := planOf(inviteeTenantID)
	if np, ne, gave := extendPlanGo(ep, ee, ReferralDays, now); gave {
		setPlan(inviteeTenantID, np, ne)
		res.InviteeDays = ReferralDays
	}
	m.ReferredBy[inviteeTenantID] = inviterID
	ip, ie := planOf(inviterID)
	skipReason := ""
	if np, ne, gave := extendPlanGo(ip, ie, ReferralDays, now); gave {
		setPlan(inviterID, np, ne)
		res.InviterDays = ReferralDays
	} else {
		skipReason = "该档位不叠加邀请天数"
	}
	for _, w := range m.Workspaces {
		if w.TenantID == inviterID {
			title, body := referralNotifyTitleBody(res.InviterDays, skipReason)
			m.Notifications = append(m.Notifications, Notification{ID: newCUIDish(), Kind: "system", Title: title, Body: body, CreatedAt: now})
			break
		}
	}
	return res, nil
}
