package store

import (
	"context"
	"time"

	"iyunci.cn/beacon/internal/account"
)

// PG 注销预览：先展开 scope（workspace/account id 集合），再逐表 count。
// 36 项与 TS dataInventory 一一对位（含 skills/workflows 两项合成）。
func (p *Postgres) DeletionPlanData(ctx context.Context, tenantID, memberID string) (*DeletionPlanData, error) {
	out := &DeletionPlanData{Plan: "free", Counts: map[string]int{}, Others: []account.MemberLite{}}
	var plan string
	var exp *time.Time
	if err := p.Pool.QueryRow(ctx, `SELECT COALESCE(plan,'free'),"planExpiresAt" FROM "Tenant" WHERE id=$1`, tenantID).Scan(&plan, &exp); err == nil {
		out.Plan = plan
		out.PlanExpiresAt = exp
	}
	rows, err := p.Pool.Query(ctx, `SELECT id,name,role FROM "Member" WHERE "tenantId"=$1 AND id<>$2 ORDER BY "createdAt" ASC`, tenantID, memberID)
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var m account.MemberLite
			if rows.Scan(&m.ID, &m.Name, &m.Role) == nil {
				out.Others = append(out.Others, m)
			}
		}
	}
	var wsIDs, accIDs []string
	if r2, err := p.Pool.Query(ctx, `SELECT id FROM "Workspace" WHERE "tenantId"=$1`, tenantID); err == nil {
		defer r2.Close()
		for r2.Next() {
			var id string
			if r2.Scan(&id) == nil {
				wsIDs = append(wsIDs, id)
			}
		}
	}
	if r3, err := p.Pool.Query(ctx, `SELECT id FROM "CreatorAccount" WHERE "workspaceId"=ANY($1)`, wsIDs); err == nil {
		defer r3.Close()
		for r3.Next() {
			var id string
			if r3.Scan(&id) == nil {
				accIDs = append(accIDs, id)
			}
		}
	}
	count := func(key, q string, args ...any) {
		var n int
		if err := p.Pool.QueryRow(ctx, q, args...).Scan(&n); err == nil {
			out.Counts[key] = n
		}
	}
	byAcc := `"accountId"=ANY($1)`
	count("members", `SELECT count(*) FROM "Member" WHERE "tenantId"=$1`, tenantID)
	count("accounts", `SELECT count(*) FROM "CreatorAccount" WHERE "workspaceId"=ANY($1)`, wsIDs)
	count("personaVersions", `SELECT count(*) FROM "PersonaVersion" WHERE `+byAcc, accIDs)
	count("materials", `SELECT count(*) FROM "Material" WHERE `+byAcc, accIDs)
	count("ownPosts", `SELECT count(*) FROM "OwnPost" WHERE `+byAcc, accIDs)
	count("topics", `SELECT count(*) FROM "TopicIdea" WHERE `+byAcc, accIDs)
	count("drafts", `SELECT count(*) FROM "Draft" WHERE `+byAcc, accIDs)
	count("draftVersions", `SELECT count(*) FROM "DraftVersion" WHERE "draftId" IN (SELECT id FROM "Draft" WHERE `+byAcc+`)`, accIDs)
	count("complianceChecks", `SELECT count(*) FROM "ComplianceCheck" WHERE "draftId" IN (SELECT id FROM "Draft" WHERE `+byAcc+`)`, accIDs)
	count("publishRecords", `SELECT count(*) FROM "PublishRecord" WHERE `+byAcc, accIDs)
	count("snapshots", `SELECT count(*) FROM "PerformanceSnapshot" WHERE "publishId" IN (SELECT id FROM "PublishRecord" WHERE `+byAcc+`)`, accIDs)
	count("dailyStats", `SELECT count(*) FROM "AccountDailyStat" WHERE `+byAcc, accIDs)
	count("audience", `SELECT count(*) FROM "AudienceProfile" WHERE `+byAcc, accIDs)
	count("reviews", `SELECT count(*) FROM "ReviewReport" WHERE `+byAcc, accIDs)
	count("advisorSessions", `SELECT count(*) FROM "AdvisorSession" WHERE `+byAcc, accIDs)
	count("advisorOpinions", `SELECT count(*) FROM "AdvisorOpinion" WHERE "sessionId" IN (SELECT id FROM "AdvisorSession" WHERE `+byAcc+`)`, accIDs)
	count("advisorPersonas", `SELECT count(*) FROM "AdvisorPersona" WHERE `+byAcc, accIDs)
	byWs := `"workspaceId"=ANY($1)`
	count("memories", `SELECT count(*) FROM "MemoryEntry" WHERE `+byWs, wsIDs)
	count("inspirations", `SELECT count(*) FROM "InspirationItem" WHERE `+byWs, wsIDs)
	count("readerComments", `SELECT count(*) FROM "ReaderComment" WHERE `+byWs, wsIDs)
	count("mediaAssets", `SELECT count(*) FROM "MediaAsset" WHERE `+byWs, wsIDs)
	count("watchlist", `SELECT count(*) FROM "WatchlistItem" WHERE `+byWs, wsIDs)
	count("tasks", `SELECT count(*) FROM "TaskItem" WHERE `+byWs, wsIDs)
	count("notifications", `SELECT count(*) FROM "Notification" WHERE `+byWs, wsIDs)
	count("providers", `SELECT count(*) FROM "ModelProvider" WHERE "tenantId"=$1`, tenantID)
	count("bots", `SELECT count(*) FROM "BotIntegration" WHERE `+byWs, wsIDs)
	count("ingestTokens", `SELECT count(*) FROM "IngestToken" WHERE `+byWs+` AND "revokedAt" IS NULL`, wsIDs)
	var skillInstalls, customSkills, wfInstalls, customWf int
	_ = p.Pool.QueryRow(ctx, `SELECT count(*) FROM "SkillInstall" WHERE "tenantId"=$1`, tenantID).Scan(&skillInstalls)
	_ = p.Pool.QueryRow(ctx, `SELECT count(*) FROM "ContentSkill" WHERE "tenantId"=$1`, tenantID).Scan(&customSkills)
	out.Counts["skills"] = skillInstalls + customSkills
	_ = p.Pool.QueryRow(ctx, `SELECT count(*) FROM "WorkflowInstall" WHERE "tenantId"=$1`, tenantID).Scan(&wfInstalls)
	_ = p.Pool.QueryRow(ctx, `SELECT count(*) FROM "WorkflowTemplate" WHERE "tenantId"=$1`, tenantID).Scan(&customWf)
	out.Counts["workflows"] = wfInstalls + customWf
	count("schedules", `SELECT count(*) FROM "ScheduledAgent" WHERE `+byWs, wsIDs)
	count("taskPresets", `SELECT count(*) FROM "TaskPreset" WHERE `+byWs, wsIDs)
	count("coverStyles", `SELECT count(*) FROM "CoverStylePreset" WHERE `+byWs, wsIDs)
	count("browserTasks", `SELECT count(*) FROM "BrowserTask" WHERE `+byWs, wsIDs)
	count("agentLedgers", `SELECT count(*) FROM "AgentLedger" WHERE `+byWs+` AND kind='kv'`, wsIDs)
	count("orders", `SELECT count(*) FROM "PaymentOrder" WHERE "tenantId"=$1`, tenantID)
	count("llmLogs", `SELECT count(*) FROM "LlmCallLog" WHERE "tenantId"=$1`, tenantID)
	return out, nil
}
