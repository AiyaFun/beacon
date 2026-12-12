package store

// 全量数据导出（PIPL 可携带权）数据面：对位 lib/account/export.ts + inventory.ts。
// 铁律：凭证类字段永不进导出（apiKeyEnc/secretsEnc/ingestToken/会话/邀请/embedding/图片字节），
// 含密表一律显式列清单；手机号打码在 api 层做，store 只回原始行供组装。

import (
	"context"
	"fmt"
	"strings"
	"time"
)

type ExportStore interface {
	BuildAccountExport(ctx context.Context, tenantID, memberID string) (map[string]any, error)
}

func exportNorm(v any) any {
	switch x := v.(type) {
	case time.Time:
		return x.UTC().Format("2006-01-02T15:04:05.000Z")
	case []byte:
		return string(x)
	case int64:
		return int(x)
	default:
		return v
	}
}

func (p *Postgres) exportRows(ctx context.Context, table, where string, args []any, cols []string, order string, limit int) ([]map[string]any, error) {
	q := `SELECT "` + strings.Join(cols, `","`) + `" FROM "` + table + `"`
	if where != "" {
		q += " WHERE " + where
	}
	if order != "" {
		q += " ORDER BY " + order
	}
	if limit > 0 {
		q += fmt.Sprintf(" LIMIT %d", limit)
	}
	rows, err := p.Pool.Query(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", table, err)
	}
	defer rows.Close()
	var out []map[string]any
	for rows.Next() {
		vals, err := rows.Values()
		if err != nil {
			return nil, err
		}
		m := map[string]any{}
		for i, c := range cols {
			m[c] = exportNorm(vals[i])
		}
		out = append(out, m)
	}
	if out == nil {
		out = []map[string]any{}
	}
	return out, rows.Err()
}

func (p *Postgres) exportCount(ctx context.Context, table, where string, args []any) (int, error) {
	var n int
	err := p.Pool.QueryRow(ctx, `SELECT count(*) FROM "`+table+`" WHERE `+where, args...).Scan(&n)
	return n, err
}

func inList(vals []string) (string, []any) {
	if len(vals) == 0 {
		return "(SELECT NULL WHERE false)", nil
	}
	args := make([]any, len(vals))
	for i, v := range vals {
		args[i] = v
	}
	return fmt.Sprintf("ANY($1::text[])"), nil
}

func textArray(vals []string) any {
	if vals == nil {
		vals = []string{}
	}
	return vals
}

// BuildAccountExport 组装导出包（结构与 TS ExportBundle 同构）。
func (p *Postgres) BuildAccountExport(ctx context.Context, tenantID, memberID string) (map[string]any, error) {
	wsRows, err := p.exportRows(ctx, "Workspace", `"tenantId"=$1`, []any{tenantID}, []string{"id"}, "", 0)
	if err != nil {
		return nil, err
	}
	var wsIDs []string
	for _, w := range wsRows {
		wsIDs = append(wsIDs, w["id"].(string))
	}
	accRows, err := p.exportRows(ctx, "CreatorAccount", `"workspaceId"=ANY($1::text[])`, []any{textArray(wsIDs)}, []string{"id"}, "", 0)
	if err != nil {
		return nil, err
	}
	var accIDs []string
	for _, a := range accRows {
		accIDs = append(accIDs, a["id"].(string))
	}
	byAcc := `"accountId"=ANY($1::text[])`
	byWs := `"workspaceId"=ANY($1::text[])`
	accArg := []any{textArray(accIDs)}
	wsArg := []any{textArray(wsIDs)}

	tenantRows, err := p.exportRows(ctx, "Tenant", `id=$1`, []any{tenantID}, []string{"id", "name", "plan", "planExpiresAt", "createdAt"}, "", 0)
	if err != nil {
		return nil, err
	}
	meRows, err := p.exportRows(ctx, "Member", `id=$1`, []any{memberID}, []string{"id", "name", "phone", "email", "wechatOpenId", "role", "status", "consentAt", "consentVersion", "createdAt"}, "", 0)
	if err != nil {
		return nil, err
	}
	memberRows, err := p.exportRows(ctx, "Member", `"tenantId"=$1`, []any{tenantID}, []string{"id", "name", "phone", "wechatOpenId", "role", "status", "createdAt"}, `"createdAt" ASC`, 0)
	if err != nil {
		return nil, err
	}
	wsFull, err := p.exportRows(ctx, "Workspace", `"tenantId"=$1`, []any{tenantID}, []string{"id", "name", "automationConfig", "ingestToken", "createdAt"}, "", 0)
	if err != nil {
		return nil, err
	}
	accounts, err := p.exportRows(ctx, "CreatorAccount", byWs, wsArg, []string{"id", "workspaceId", "name", "platform", "handle", "avatar", "personaCard", "styleFingerprint", "status", "createdAt", "updatedAt"}, `"createdAt" ASC`, 0)
	if err != nil {
		return nil, err
	}

	accountScoped := map[string][]string{
		"personaVersions":  {"PersonaVersion", "id", "accountId", "version", "snapshot", "editedBy", "createdAt"},
		"materials":        {"Material", "id", "accountId", "type", "content", "tags", "createdAt", "updatedAt"},
		"ownPosts":         {"OwnPost", "id", "accountId", "platform", "title", "contentRef", "publishedAt", "metrics", "createdAt"},
		"dailyStats":       {"AccountDailyStat", "id", "accountId", "platform", "date", "followers", "followerDelta", "views", "interactions", "source", "createdAt", "updatedAt"},
		"audienceProfiles": {"AudienceProfile", "id", "accountId", "platform", "gender", "age", "region", "interest", "source", "updatedAt"},
		"topics":           {"TopicIdea", "id", "accountId", "title", "angle", "angleShape", "rationale", "scores", "totalScore", "sourceType", "sourceRef", "queue", "evidence", "windowHint", "blueSea", "state", "rejectReason", "isExploration", "mocked", "degraded", "createdAt"},
		"reviewReports":    {"ReviewReport", "id", "accountId", "kind", "refId", "period", "content", "mocked", "createdAt"},
		"advisorPersonas":  {"AdvisorPersona", "id", "accountId", "key", "name", "role", "emoji", "stance", "focus", "source", "enabled", "weight", "adoptedCount", "rejectedCount", "learnedNotes", "createdAt", "updatedAt"},
	}
	grouped := map[string]map[string][]map[string]any{}
	for key, spec := range accountScoped {
		rows, rerr := p.exportRows(ctx, spec[0], byAcc, accArg, spec[1:], `"createdAt" ASC`, 0)
		if rerr != nil {
			return nil, rerr
		}
		g := map[string][]map[string]any{}
		for _, r := range rows {
			id, _ := r["accountId"].(string)
			g[id] = append(g[id], r)
		}
		grouped[key] = g
	}

	// 草稿 + 版本 + 合规（按 draft 归属）
	drafts, err := p.exportRows(ctx, "Draft", byAcc, accArg, []string{"id", "accountId", "topicId", "title", "platform", "status", "parentDraftId", "coverAssetId", "createdAt", "updatedAt"}, `"createdAt" ASC`, 0)
	if err != nil {
		return nil, err
	}
	var draftIDs []string
	for _, d := range drafts {
		draftIDs = append(draftIDs, d["id"].(string))
	}
	versions, err := p.exportRows(ctx, "DraftVersion", `"draftId"=ANY($1::text[])`, []any{textArray(draftIDs)}, []string{"id", "draftId", "seq", "authorType", "content", "diffFromPrev", "createdAt"}, `"seq" ASC`, 0)
	if err != nil {
		return nil, err
	}
	checks, err := p.exportRows(ctx, "ComplianceCheck", `"draftId"=ANY($1::text[])`, []any{textArray(draftIDs)}, []string{"id", "draftId", "platform", "hits", "riskLevel", "checkedAt"}, `"checkedAt" ASC`, 0)
	if err != nil {
		return nil, err
	}
	verByDraft, chkByDraft := groupRows(versions, "draftId"), groupRows(checks, "draftId")
	draftsByAcc := groupRows(drafts, "accountId")
	for _, d := range drafts {
		id := d["id"].(string)
		d["versions"] = verByDraft[id]
		d["checks"] = chkByDraft[id]
		if d["versions"] == nil {
			d["versions"] = []map[string]any{}
		}
		if d["checks"] == nil {
			d["checks"] = []map[string]any{}
		}
	}

	// 发布 + 快照
	pubs, err := p.exportRows(ctx, "PublishRecord", byAcc, accArg, []string{"id", "accountId", "topicId", "draftId", "platform", "title", "contentText", "platformItemId", "needsBackfill", "publishedAt", "metrics", "fromRecommend"}, `"publishedAt" ASC`, 0)
	if err != nil {
		return nil, err
	}
	var pubIDs []string
	for _, r := range pubs {
		pubIDs = append(pubIDs, r["id"].(string))
	}
	snaps, err := p.exportRows(ctx, "PerformanceSnapshot", `"publishId"=ANY($1::text[])`, []any{textArray(pubIDs)}, []string{"id", "publishId", "metrics", "takenAt", "source", "milestone"}, `"takenAt" ASC`, 0)
	if err != nil {
		return nil, err
	}
	snapByPub := groupRows(snaps, "publishId")
	pubsByAcc := groupRows(pubs, "accountId")
	for _, r := range pubs {
		r["snapshots"] = snapByPub[r["id"].(string)]
		if r["snapshots"] == nil {
			r["snapshots"] = []map[string]any{}
		}
	}

	// 智囊团会话 + 发言
	sessions, err := p.exportRows(ctx, "AdvisorSession", byAcc, accArg, []string{"id", "accountId", "trigger", "topicSeed", "draftRef", "status", "summary", "createdAt"}, `"createdAt" ASC`, 0)
	if err != nil {
		return nil, err
	}
	var sessIDs []string
	for _, s := range sessions {
		sessIDs = append(sessIDs, s["id"].(string))
	}
	opinions, err := p.exportRows(ctx, "AdvisorOpinion", `"sessionId"=ANY($1::text[])`, []any{textArray(sessIDs)}, []string{"id", "sessionId", "personaKey", "personaName", "personaRole", "stance", "suggestion", "rationale", "adopted", "createdAt"}, `"createdAt" ASC`, 0)
	if err != nil {
		return nil, err
	}
	opBySess := groupRows(opinions, "sessionId")
	sessByAcc := groupRows(sessions, "accountId")
	for _, s := range sessions {
		s["opinions"] = opBySess[s["id"].(string)]
		if s["opinions"] == nil {
			s["opinions"] = []map[string]any{}
		}
	}

	// 工作区级
	memories, err := p.exportRows(ctx, "MemoryEntry", byWs, wsArg, []string{"id", "workspaceId", "accountId", "type", "content", "confidence", "hitCount", "active", "validFrom", "validTo", "createdAt", "updatedAt"}, `"createdAt" ASC`, 0)
	if err != nil {
		return nil, err
	}
	inspirations, err := p.exportRows(ctx, "InspirationItem", byWs, wsArg, []string{"id", "workspaceId", "accountId", "title", "note", "url", "platform", "author", "source", "tags", "state", "createdAt", "usedAt", "content", "summary", "points", "analysis", "clippedAt", "askedCount", "askedWorks", "askedBreak", "lastAskedAt"}, `"createdAt" ASC`, 0)
	if err != nil {
		return nil, err
	}
	tasks, err := p.exportRows(ctx, "TaskItem", byWs, wsArg, []string{"id", "workspaceId", "title", "done", "source", "createdAt"}, `"createdAt" ASC`, 0)
	if err != nil {
		return nil, err
	}
	notifications, err := p.exportRows(ctx, "Notification", byWs, wsArg, []string{"id", "workspaceId", "accountId", "kind", "memberId", "refId", "title", "body", "link", "read", "createdAt"}, `"createdAt" ASC`, 0)
	if err != nil {
		return nil, err
	}
	providers, err := p.exportRows(ctx, "ModelProvider", `"tenantId"=$1`, []any{tenantID}, []string{"id", "label", "vendor", "baseUrl", "model", "region", "routing", "isDefault", "status", "createdAt"}, "", 0)
	if err != nil {
		return nil, err
	}
	bots, err := p.exportRows(ctx, "BotIntegration", byWs, wsArg, []string{"id", "workspaceId", "provider", "label", "enabled", "pushEvents", "pushSchedule", "allowCommands", "lastInboundAt", "lastOutboundAt", "lastError", "createdAt"}, "", 0)
	if err != nil {
		return nil, err
	}

	// 竞对订阅（只导关系 + 竞对公开档案面）
	watchRows, err := p.Pool.Query(ctx, `SELECT w.id,w.label,w."addedAt",c.platform,c.handle,c.name,c.followers FROM "WatchlistItem" w LEFT JOIN "CompetitorAccount" c ON c.id=w."competitorId" WHERE w."workspaceId"=ANY($1::text[])`, textArray(wsIDs))
	if err != nil {
		return nil, err
	}
	var watchlist []map[string]any
	for watchRows.Next() {
		var id string
		var label, platform, handle, name *string
		var added any
		var followers int
		if err := watchRows.Scan(&id, &label, &added, &platform, &handle, &name, &followers); err != nil {
			watchRows.Close()
			return nil, err
		}
		var comp any
		if platform != nil {
			comp = map[string]any{"platform": *platform, "handle": strOr(handle), "name": strOr(name), "followers": followers}
		}
		watchlist = append(watchlist, map[string]any{"id": id, "label": label, "addedAt": exportNorm(added), "competitor": comp})
	}
	watchRows.Close()
	if watchlist == nil {
		watchlist = []map[string]any{}
	}

	// 技能/智能体/配置资产
	skillInstalls, err := p.exportJoinedInstalls(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	customSkills, err := p.exportRows(ctx, "ContentSkill", `"tenantId"=$1`, []any{tenantID}, []string{"id", "tenantId", "slug", "name", "description", "emoji", "platform", "category", "promptTemplate", "outputKind", "version", "sourceUrl", "sourceAuthor", "isBuiltin", "enabled", "createdAt", "updatedAt"}, "", 0)
	if err != nil {
		return nil, err
	}
	customWorkflows, err := p.exportRows(ctx, "WorkflowTemplate", `"tenantId"=$1`, []any{tenantID}, []string{"id", "tenantId", "slug", "name", "description", "emoji", "category", "persona", "requires", "steps", "mode", "agentConfig", "isBuiltin", "enabled", "createdBy", "createdAt", "updatedAt"}, `"createdAt" ASC`, 0)
	if err != nil {
		return nil, err
	}
	workflowInstalls, err := p.exportJoinedWorkflowInstalls(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	schedules, err := p.exportSchedules(ctx, wsIDs)
	if err != nil {
		return nil, err
	}
	taskPresets, err := p.exportRows(ctx, "TaskPreset", byWs, wsArg, []string{"id", "title", "goal", "agentTemplateId", "authMode", "preauthorizedTools", "enabled", "createdAt"}, `"createdAt" ASC`, 0)
	if err != nil {
		return nil, err
	}
	procedureSkills, err := p.exportRows(ctx, "ProcedureSkill", byWs, wsArg, []string{"id", "name", "description", "goal", "steps", "toolAllowlist", "usedCount", "createdAt"}, "", 0)
	if err != nil {
		return nil, err
	}
	agentToolDefs, err := p.exportRows(ctx, "AgentToolDef", byWs, wsArg, []string{"id", "name", "label", "description", "params", "uses", "code", "status", "usedCount", "createdAt"}, "", 0)
	if err != nil {
		return nil, err
	}
	knowledgeBindings, err := p.exportRows(ctx, "AgentKnowledgeBinding", byWs, wsArg, []string{"id", "templateId", "sourceType", "sourceId", "purpose", "priority", "enabled", "createdAt"}, "", 0)
	if err != nil {
		return nil, err
	}
	agentLedgers, err := p.exportRows(ctx, "AgentLedger", `"workspaceId"=ANY($1::text[]) AND kind='kv'`, wsArg, []string{"botSlug", "key", "value", "updatedAt"}, `"botSlug" ASC, "key" ASC`, 0)
	if err != nil {
		return nil, err
	}
	scrapeRecipes, err := p.exportRows(ctx, "ScrapeRecipe", byWs, wsArg, []string{"id", "name", "origin", "pathPattern", "fields", "rules", "version", "status", "createdAt"}, "", 0)
	if err != nil {
		return nil, err
	}
	scrapeRecords, err := p.exportRows(ctx, "ScrapeRecord", byWs, wsArg, []string{"id", "recipeId", "url", "values", "rows", "rowCount", "got", "want", "channel", "capturedAt"}, `"capturedAt" DESC`, 5000)
	if err != nil {
		return nil, err
	}
	aiCitations, err := p.exportRows(ctx, "AiCitation", byWs, wsArg, []string{"id", "engine", "question", "answerUrl", "sourceUrl", "sourceTitle", "platform", "isMine", "capturedAt"}, `"capturedAt" DESC`, 5000)
	if err != nil {
		return nil, err
	}
	coverStyles, err := p.exportRows(ctx, "CoverStylePreset", byWs, wsArg, []string{"id", "name", "description", "createdAt"}, "", 0)
	if err != nil {
		return nil, err
	}
	workItems, err := p.exportWorkItems(ctx, wsIDs)
	if err != nil {
		return nil, err
	}
	orders, err := p.exportRows(ctx, "PaymentOrder", `"tenantId"=$1`, []any{tenantID}, []string{"outTradeNo", "transactionId", "plan", "periodMonths", "amountFen", "currency", "status", "paidAt", "grantedDays", "newPlanExpiresAt", "createdAt"}, `"createdAt" ASC`, 0)
	if err != nil {
		return nil, err
	}
	complianceFeedback, err := p.exportRows(ctx, "ComplianceFeedback", `"tenantId"=$1`, []any{tenantID}, []string{"id", "tenantId", "word", "tier", "context", "reason", "status", "resolvedAt", "createdAt"}, `"createdAt" ASC`, 0)
	if err != nil {
		return nil, err
	}

	inventory, err := p.exportInventory(ctx, tenantID, wsIDs, accIDs, draftIDs, pubIDs, sessIDs)
	if err != nil {
		return nil, err
	}
	counts := map[string]any{}
	for _, r := range inventory {
		counts[r["key"].(string)] = r["count"]
	}

	// 工作区脱敏变换：ingestToken 只回有没有启用（不回值）
	var workspaces []map[string]any
	for _, w := range wsFull {
		tok, _ := w["ingestToken"].(string)
		devCount, _ := p.exportCount(ctx, "IngestToken", `"workspaceId"=$1 AND "revokedAt" IS NULL`, []any{w["id"]})
		workspaces = append(workspaces, map[string]any{
			"id": w["id"], "name": w["name"], "automationConfig": w["automationConfig"],
			"ingestTokenEnabled": tok != "" || devCount > 0, "authorizedDevices": devCount, "createdAt": w["createdAt"],
		})
	}

	var creatorAccounts []map[string]any
	for _, a := range accounts {
		id := a["id"].(string)
		entry := map[string]any{}
		for k, v := range a {
			entry[k] = v
		}
		for key := range accountScoped {
			entry[key] = grouped[key][id]
			if entry[key] == nil {
				entry[key] = []map[string]any{}
			}
		}
		entry["drafts"] = draftsByAcc[id]
		if entry["drafts"] == nil {
			entry["drafts"] = []map[string]any{}
		}
		entry["publishRecords"] = pubsByAcc[id]
		if entry["publishRecords"] == nil {
			entry["publishRecords"] = []map[string]any{}
		}
		entry["advisorSessions"] = sessByAcc[id]
		if entry["advisorSessions"] == nil {
			entry["advisorSessions"] = []map[string]any{}
		}
		creatorAccounts = append(creatorAccounts, entry)
	}
	if creatorAccounts == nil {
		creatorAccounts = []map[string]any{}
	}

	var tenant any
	if len(tenantRows) > 0 {
		tenant = tenantRows[0]
	}
	var me any
	if len(meRows) > 0 {
		me = maskMember(meRows[0])
	}
	var members []map[string]any
	for _, m := range memberRows {
		members = append(members, maskMember(m))
	}
	if members == nil {
		members = []map[string]any{}
	}

	return map[string]any{
		"meta": map[string]any{
			"product": "烽火台 · 跨平台内容作战室", "formatVersion": "1",
			"exportedAt": time.Now().UTC().Format("2006-01-02T15:04:05.000Z"), "exportedBy": memberID,
			"tenantId": tenantID, "legalVersion": "2026.09.7",
			"scope": "当前工作区（租户）的全部业务数据。团队成员共享同一份数据，故导出范围与角色无关。",
			"excluded": []string{
				"API Key / 机器人密钥 / 采集令牌 / 登录会话 token —— 属访问凭证而非用户数据，导出即等于把钥匙交出去",
				"记忆条目的向量（embedding）—— 数百维浮点数组，对人不可读且会把文件撑大一个量级；记忆正文已完整导出",
				"全局共享的竞对档案与热榜原文 —— 不属于本工作区的数据，只导出你的订阅关系",
			},
			"inventory": inventory,
		},
		"account": me, "tenant": tenant, "members": members, "workspaces": workspaces,
		"creatorAccounts": creatorAccounts,
		"memories":        memories, "inspirations": inspirations, "watchlist": watchlist,
		"tasks": tasks, "notifications": notifications,
		"modelProviders": providers, "botIntegrations": bots,
		"skills": map[string]any{"installs": skillInstalls, "custom": customSkills},
		"agents": map[string]any{
			"installs": workflowInstalls, "custom": customWorkflows, "schedules": schedules,
			"coverStyles": coverStyles, "scrapeRecipes": scrapeRecipes, "procedureSkills": procedureSkills,
			"aiTools": agentToolDefs, "knowledgeBindings": knowledgeBindings, "workItems": workItems,
			"aiCitations": aiCitations, "scrapeRecords": scrapeRecords, "taskPresets": taskPresets,
			"agentLedgers": agentLedgers,
		},
		"complianceFeedback": complianceFeedback,
		"payments":           orders,
		"counts":             counts,
	}, nil
}

func strOr(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func groupRows(rows []map[string]any, key string) map[string][]map[string]any {
	out := map[string][]map[string]any{}
	for _, r := range rows {
		id, _ := r[key].(string)
		out[id] = append(out[id], r)
	}
	return out
}

func maskMember(m map[string]any) map[string]any {
	phone, _ := m["phone"].(string)
	masked := any(nil)
	if phone != "" {
		if len(phone) == 11 {
			masked = phone[:3] + "****" + phone[7:]
		} else {
			masked = phone
		}
	}
	out := map[string]any{
		"id": m["id"], "name": m["name"], "phone": masked,
		"wechatBound": m["wechatOpenId"] != nil && m["wechatOpenId"] != "",
		"role":        m["role"], "status": m["status"], "createdAt": m["createdAt"],
	}
	if v, ok := m["email"]; ok {
		out["email"] = v
	}
	if v, ok := m["consentAt"]; ok {
		out["consentAt"] = v
	}
	if v, ok := m["consentVersion"]; ok {
		out["consentVersion"] = v
	}
	return out
}

func (p *Postgres) exportJoinedInstalls(ctx context.Context, tenantID string) ([]map[string]any, error) {
	rows, err := p.Pool.Query(ctx, `SELECT i.id,i.enabled,i."createdAt",s.slug,s.name,s.platform,s.category,s."isBuiltin" FROM "SkillInstall" i LEFT JOIN "ContentSkill" s ON s.id=i."skillId" WHERE i."tenantId"=$1`, tenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []map[string]any
	for rows.Next() {
		var id, slug, name, platform, category *string
		var enabled, builtin bool
		var created any
		if err := rows.Scan(&id, &enabled, &created, &slug, &name, &platform, &category, &builtin); err != nil {
			return nil, err
		}
		out = append(out, map[string]any{"id": id, "enabled": enabled, "createdAt": exportNorm(created), "skill": map[string]any{"slug": strOr(slug), "name": strOr(name), "platform": strOr(platform), "category": strOr(category), "isBuiltin": builtin}})
	}
	if out == nil {
		out = []map[string]any{}
	}
	return out, rows.Err()
}

func (p *Postgres) exportJoinedWorkflowInstalls(ctx context.Context, tenantID string) ([]map[string]any, error) {
	rows, err := p.Pool.Query(ctx, `SELECT i.id,i.enabled,i."installedAt",t.slug,t.name,t.emoji,t.category,t."isBuiltin" FROM "WorkflowInstall" i LEFT JOIN "WorkflowTemplate" t ON t.id=i."templateId" WHERE i."tenantId"=$1`, tenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []map[string]any
	for rows.Next() {
		var id, slug, name, emoji, category *string
		var enabled, builtin bool
		var at any
		if err := rows.Scan(&id, &enabled, &at, &slug, &name, &emoji, &category, &builtin); err != nil {
			return nil, err
		}
		out = append(out, map[string]any{"id": id, "enabled": enabled, "installedAt": exportNorm(at), "template": map[string]any{"slug": strOr(slug), "name": strOr(name), "emoji": strOr(emoji), "category": strOr(category), "isBuiltin": builtin}})
	}
	if out == nil {
		out = []map[string]any{}
	}
	return out, rows.Err()
}

func (p *Postgres) exportSchedules(ctx context.Context, wsIDs []string) ([]map[string]any, error) {
	rows, err := p.Pool.Query(ctx, `SELECT s.id,s."atHour",s."atMinute",s.weekdays,s.enabled,s."lastRunAt",s."lastStatus",s."createdAt",t.slug,t.name FROM "ScheduledAgent" s LEFT JOIN "WorkflowTemplate" t ON t.id=s."templateId" WHERE s."workspaceId"=ANY($1::text[]) ORDER BY s."createdAt" ASC`, textArray(wsIDs))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []map[string]any
	for rows.Next() {
		var id string
		var atHour, atMinute int
		var weekdays *string
		var enabled bool
		var lastRun, created any
		var lastStatus, slug, name *string
		if err := rows.Scan(&id, &atHour, &atMinute, &weekdays, &enabled, &lastRun, &lastStatus, &created, &slug, &name); err != nil {
			return nil, err
		}
		out = append(out, map[string]any{"id": id, "template": map[string]any{"slug": strOr(slug), "name": strOr(name)}, "atHour": atHour, "atMinute": atMinute, "weekdays": strOr(weekdays), "enabled": enabled, "lastRunAt": exportNorm(lastRun), "lastStatus": lastStatus, "createdAt": exportNorm(created)})
	}
	if out == nil {
		out = []map[string]any{}
	}
	return out, rows.Err()
}

func (p *Postgres) exportWorkItems(ctx context.Context, wsIDs []string) ([]map[string]any, error) {
	items, err := p.exportRows(ctx, "ContentWorkItem", `"workspaceId"=ANY($1::text[])`, []any{textArray(wsIDs)}, []string{"id", "workspaceId", "accountId", "title", "stage", "status", "ownerMemberId", "agentTemplateId", "dueAt", "inputs", "acceptance", "topicId", "draftId", "publishPlanId", "publishRecordId", "rejectReason", "reworkCount", "acceptedAt", "createdAt"}, `"createdAt" ASC`, 0)
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, w := range items {
		ids = append(ids, w["id"].(string))
	}
	events, err := p.exportRows(ctx, "WorkItemEvent", `"workItemId"=ANY($1::text[])`, []any{textArray(ids)}, []string{"workItemId", "kind", "fromStage", "toStage", "note", "refKind", "refId", "memberId", "createdAt"}, `"createdAt" ASC`, 0)
	if err != nil {
		return nil, err
	}
	runs, err := p.exportRows(ctx, "WorkItemRun", `"workItemId"=ANY($1::text[])`, []any{textArray(ids)}, []string{"workItemId", "runId"}, "", 0)
	if err != nil {
		return nil, err
	}
	evBy, runBy := groupRows(events, "workItemId"), groupRows(runs, "workItemId")
	for _, w := range items {
		id := w["id"].(string)
		delete(w, "workspaceId")
		var evs []map[string]any
		for _, e := range evBy[id] {
			evs = append(evs, map[string]any{"kind": e["kind"], "fromStage": e["fromStage"], "toStage": e["toStage"], "note": e["note"], "refKind": e["refKind"], "refId": e["refId"], "memberId": e["memberId"], "at": e["createdAt"]})
		}
		if evs == nil {
			evs = []map[string]any{}
		}
		var runIDs []any
		for _, r := range runBy[id] {
			runIDs = append(runIDs, r["runId"])
		}
		if runIDs == nil {
			runIDs = []any{}
		}
		w["events"] = evs
		w["runIds"] = runIDs
	}
	if items == nil {
		items = []map[string]any{}
	}
	return items, nil
}

func (p *Postgres) exportInventory(ctx context.Context, tenantID string, wsIDs, accIDs, draftIDs, pubIDs, sessIDs []string) ([]map[string]any, error) {
	type spec struct {
		key, label, table, where string
		args                     []any
	}
	accArg, wsArg := []any{textArray(accIDs)}, []any{textArray(wsIDs)}
	tenArg := []any{tenantID}
	specs := []spec{
		{"members", "团队成员", "Member", `"tenantId"=$1`, tenArg},
		{"accounts", "创作者账号（含人设卡）", "CreatorAccount", `"workspaceId"=ANY($1::text[])`, wsArg},
		{"personaVersions", "人设历史版本", "PersonaVersion", `"accountId"=ANY($1::text[])`, accArg},
		{"materials", "素材库条目", "Material", `"accountId"=ANY($1::text[])`, accArg},
		{"ownPosts", "历史作品", "OwnPost", `"accountId"=ANY($1::text[])`, accArg},
		{"topics", "选题", "TopicIdea", `"accountId"=ANY($1::text[])`, accArg},
		{"drafts", "草稿", "Draft", `"accountId"=ANY($1::text[])`, accArg},
		{"draftVersions", "草稿版本", "DraftVersion", `"draftId"=ANY($1::text[])`, []any{textArray(draftIDs)}},
		{"complianceChecks", "合规检测记录", "ComplianceCheck", `"draftId"=ANY($1::text[])`, []any{textArray(draftIDs)}},
		{"publishRecords", "发布记录", "PublishRecord", `"accountId"=ANY($1::text[])`, accArg},
		{"snapshots", "表现快照", "PerformanceSnapshot", `"publishId"=ANY($1::text[])`, []any{textArray(pubIDs)}},
		{"dailyStats", "账号逐日数据", "AccountDailyStat", `"accountId"=ANY($1::text[])`, accArg},
		{"audience", "受众画像", "AudienceProfile", `"accountId"=ANY($1::text[])`, accArg},
		{"reviews", "AI 复盘报告", "ReviewReport", `"accountId"=ANY($1::text[])`, accArg},
		{"advisorSessions", "智囊团会诊", "AdvisorSession", `"accountId"=ANY($1::text[])`, accArg},
		{"advisorOpinions", "智囊团发言", "AdvisorOpinion", `"sessionId"=ANY($1::text[])`, []any{textArray(sessIDs)}},
		{"advisorPersonas", "智囊团人物卡", "AdvisorPersona", `"accountId"=ANY($1::text[])`, accArg},
		{"memories", "记忆条目", "MemoryEntry", `"workspaceId"=ANY($1::text[])`, wsArg},
		{"inspirations", "灵感收集箱", "InspirationItem", `"workspaceId"=ANY($1::text[])`, wsArg},
		{"readerComments", "读者原声（评论正文 · 90 天自动删）", "ReaderComment", `"workspaceId"=ANY($1::text[])`, wsArg},
		{"mediaAssets", "封面与形象素材（图片 · 可在封面工位删除）", "MediaAsset", `"workspaceId"=ANY($1::text[])`, wsArg},
		{"watchlist", "竞对订阅", "WatchlistItem", `"workspaceId"=ANY($1::text[])`, wsArg},
		{"tasks", "待办", "TaskItem", `"workspaceId"=ANY($1::text[])`, wsArg},
		{"notifications", "站内通知", "Notification", `"workspaceId"=ANY($1::text[])`, wsArg},
		{"providers", "模型渠道（含加密的 API Key）", "ModelProvider", `"tenantId"=$1`, tenArg},
		{"bots", "机器人集成（含加密密钥）", "BotIntegration", `"workspaceId"=ANY($1::text[])`, wsArg},
		{"ingestTokens", "已授权的插件设备（采集令牌）", "IngestToken", `"workspaceId"=ANY($1::text[]) AND "revokedAt" IS NULL`, wsArg},
		{"orders", "支付订单", "PaymentOrder", `"tenantId"=$1`, tenArg},
		{"llmLogs", "AI 调用日志", "LlmCallLog", `"tenantId"=$1`, tenArg},
		{"schedules", "定时智能体计划", "ScheduledAgent", `"workspaceId"=ANY($1::text[])`, wsArg},
		{"taskPresets", "一键任务卡", "TaskPreset", `"workspaceId"=ANY($1::text[])`, wsArg},
		{"coverStyles", "封面风格库", "CoverStylePreset", `"workspaceId"=ANY($1::text[])`, wsArg},
		{"browserTasks", "派给插件的任务", "BrowserTask", `"workspaceId"=ANY($1::text[])`, wsArg},
		{"agentLedgers", "智能体台账（bot 自己记的盯单与进度）", "AgentLedger", `"workspaceId"=ANY($1::text[]) AND kind='kv'`, wsArg},
	}
	var out []map[string]any
	for _, s := range specs {
		n, err := p.exportCount(ctx, s.table, s.where, s.args)
		if err != nil {
			return nil, err
		}
		out = append(out, map[string]any{"key": s.key, "label": s.label, "count": n})
	}
	si, err := p.exportCount(ctx, "SkillInstall", `"tenantId"=$1`, tenArg)
	if err != nil {
		return nil, err
	}
	cs, err := p.exportCount(ctx, "ContentSkill", `"tenantId"=$1`, tenArg)
	if err != nil {
		return nil, err
	}
	wi, err := p.exportCount(ctx, "WorkflowInstall", `"tenantId"=$1`, tenArg)
	if err != nil {
		return nil, err
	}
	cw, err := p.exportCount(ctx, "WorkflowTemplate", `"tenantId"=$1`, tenArg)
	if err != nil {
		return nil, err
	}
	// 插回 TS 顺序位置（skills/workflows 在 ingestTokens 与 schedules 之间）
	var final []map[string]any
	for _, r := range out {
		if r["key"] == "schedules" {
			final = append(final,
				map[string]any{"key": "skills", "label": "技能安装 / 自建技能", "count": si + cs},
				map[string]any{"key": "workflows", "label": "智能体（工作流模板安装 / 自建）", "count": wi + cw})
		}
		final = append(final, r)
	}
	return final, nil
}

// Memory 实现（单测）：空租户导出包骨架。
func (m *Memory) BuildAccountExport(_ context.Context, tenantID, memberID string) (map[string]any, error) {
	return map[string]any{
		"meta":            map[string]any{"product": "烽火台 · 跨平台内容作战室", "formatVersion": "1", "exportedBy": memberID, "tenantId": tenantID, "legalVersion": "2026.09.7", "inventory": []map[string]any{}},
		"creatorAccounts": []map[string]any{}, "counts": map[string]any{},
	}, nil
}
