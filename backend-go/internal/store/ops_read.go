package store

// ops 域读面（轮9）：对位 TS app/(ops)/ops 七页取数 + lib/ops/admin.ts 超管解析。
// 敏感口径：PlatformProvider 只回 HasKey（有无），绝不回 apiKeyEnc 内容；
// 租户成员只回 TS 页同字段（name/phone/email/role/status/platformAdmin），不扩权。

import (
	"context"
	"sort"
	"time"
)

type OpsMemberRow struct {
	ID, Name, TenantID string
	Phone, Email       *string
	Status             string
	PlatformAdmin      bool
}

type OpsTenantRow struct {
	ID, Name, Plan, Status string
	PlanExpiresAt          *time.Time
	CreatedAt              time.Time
}

type OpsTenantMember struct {
	ID, Name, Role, Status string
	Phone, Email           *string
	PlatformAdmin          bool
}

type OpsAuditRow struct {
	ID, ActorMemberID, ActorName, Action, TargetType, TargetID, TargetLabel, Detail string
	CreatedAt                                                                       time.Time
}

type OpsProviderRow struct {
	ID, Label, Vendor, BaseURL, Model, Region, Routing string
	IsDefault, Enabled, HasKey                         bool
	CreatedAt                                          time.Time
}

type OpsJobRow struct {
	ID, Name, Track, Status string
	Detail                  *string
	StartedAt               time.Time
	FinishedAt              *time.Time
	DurationMs              *int
}

type OpsFunnelEvent struct {
	Name      string
	Meta      string
	VisitorID *string
	TenantID  *string
}

type OpsRuleRow struct {
	ID, Platform, Field, Selectors, Anchors, Status, Source, Note string
	Version                                                       int
	HitRate                                                       *float64
	IncidentID, ReviewedBy                                        *string
	CreatedAt                                                     time.Time
}

type OpsIncidentRow struct {
	ID, WorkspaceID, Platform, Scope, Field, Status string
	CreatedAt                                       time.Time
}

type OpsGapRow struct {
	ID, Args, Goal, WorkspaceID string
	CreatedAt                   time.Time
}

type OpsReadStore interface {
	OpsMember(ctx context.Context, memberID string) (*OpsMemberRow, error)
	OpsSetPlatformAdmin(ctx context.Context, memberID string) error
	OpsTenants(ctx context.Context, keyword string, take int) ([]OpsTenantRow, int, error)
	OpsTenantMembers(ctx context.Context, tenantID string) ([]OpsTenantMember, error)
	OpsAudit(ctx context.Context, action string, take int) ([]OpsAuditRow, error)
	OpsProviders(ctx context.Context) ([]OpsProviderRow, error)
	OpsPlatformSetting(ctx context.Context, key string) (string, error)
	OpsLLMStats(ctx context.Context, since time.Time) (calls int, cost float64, mocked int, err error)
	OpsLLMGroup(ctx context.Context, by string, since time.Time) ([]struct {
		Key   string
		Count int
		Cost  float64
	}, error)
	OpsJobs(ctx context.Context, status string, since time.Time, take int) ([]OpsJobRow, error)
	OpsFailedJobCount(ctx context.Context, since time.Time) (int, error)
	OpsFunnelEvents(ctx context.Context, since time.Time) ([]OpsFunnelEvent, error)
	OpsReferralCount(ctx context.Context, since time.Time) (int, error)
	OpsNotedRuns(ctx context.Context, since time.Time, take int) ([]CollectionRunRow, error)
	OpsRunCount(ctx context.Context, since time.Time) (int, error)
	OpsRules(ctx context.Context, take int) ([]OpsRuleRow, error)
	OpsIncidents(ctx context.Context, take int) ([]OpsIncidentRow, error)
	OpsGapSteps(ctx context.Context, take int) ([]OpsGapRow, error)
	OpsCrawlerHits(ctx context.Context, cutoffDay string) ([]CrawlerHitRow, error)
}

func (p *Postgres) OpsMember(ctx context.Context, memberID string) (*OpsMemberRow, error) {
	var m OpsMemberRow
	err := p.Pool.QueryRow(ctx, `SELECT id,name,"tenantId",phone,email,status,"platformAdmin" FROM "Member" WHERE id=$1`, memberID).
		Scan(&m.ID, &m.Name, &m.TenantID, &m.Phone, &m.Email, &m.Status, &m.PlatformAdmin)
	if err != nil {
		return nil, nil
	}
	return &m, nil
}

func (p *Postgres) OpsSetPlatformAdmin(ctx context.Context, memberID string) error {
	_, err := p.Pool.Exec(ctx, `UPDATE "Member" SET "platformAdmin"=true WHERE id=$1`, memberID)
	return err
}

func (p *Postgres) OpsTenants(ctx context.Context, keyword string, take int) ([]OpsTenantRow, int, error) {
	where := ""
	args := []any{}
	if keyword != "" {
		where = ` WHERE (name LIKE $1 OR id LIKE $1)`
		args = append(args, "%"+keyword+"%")
	}
	var total int
	if err := p.Pool.QueryRow(ctx, `SELECT count(*) FROM "Tenant"`+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	args = append(args, take)
	rows, err := p.Pool.Query(ctx, `SELECT id,name,plan,status,"planExpiresAt","createdAt" FROM "Tenant"`+where+` ORDER BY "createdAt" DESC LIMIT $`+itoa2(len(args)), args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var out []OpsTenantRow
	for rows.Next() {
		var t OpsTenantRow
		if err := rows.Scan(&t.ID, &t.Name, &t.Plan, &t.Status, &t.PlanExpiresAt, &t.CreatedAt); err != nil {
			return nil, 0, err
		}
		out = append(out, t)
	}
	return out, total, rows.Err()
}

func itoa2(i int) string {
	if i <= 0 {
		return "0"
	}
	var b []byte
	for i > 0 {
		b = append([]byte{byte('0' + i%10)}, b...)
		i /= 10
	}
	return string(b)
}

func (p *Postgres) OpsTenantMembers(ctx context.Context, tenantID string) ([]OpsTenantMember, error) {
	rows, err := p.Pool.Query(ctx, `SELECT id,name,role,status,phone,email,"platformAdmin" FROM "Member" WHERE "tenantId"=$1 ORDER BY "createdAt" ASC`, tenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []OpsTenantMember
	for rows.Next() {
		var m OpsTenantMember
		if err := rows.Scan(&m.ID, &m.Name, &m.Role, &m.Status, &m.Phone, &m.Email, &m.PlatformAdmin); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (p *Postgres) OpsAudit(ctx context.Context, action string, take int) ([]OpsAuditRow, error) {
	q := `SELECT id,"actorMemberId","actorName",action,"targetType","targetId","targetLabel",detail,"createdAt" FROM "AdminAuditLog"`
	args := []any{}
	if action != "" {
		q += ` WHERE action=$1`
		args = append(args, action)
	}
	args = append(args, take)
	q += ` ORDER BY "createdAt" DESC LIMIT $` + itoa2(len(args))
	rows, err := p.Pool.Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []OpsAuditRow
	for rows.Next() {
		var r OpsAuditRow
		if err := rows.Scan(&r.ID, &r.ActorMemberID, &r.ActorName, &r.Action, &r.TargetType, &r.TargetID, &r.TargetLabel, &r.Detail, &r.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (p *Postgres) OpsProviders(ctx context.Context) ([]OpsProviderRow, error) {
	rows, err := p.Pool.Query(ctx, `SELECT id,label,vendor,"baseUrl",model,region,routing,"isDefault",enabled,("apiKeyEnc"<>'') ,"createdAt" FROM "PlatformProvider" ORDER BY "createdAt" ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []OpsProviderRow
	for rows.Next() {
		var r OpsProviderRow
		if err := rows.Scan(&r.ID, &r.Label, &r.Vendor, &r.BaseURL, &r.Model, &r.Region, &r.Routing, &r.IsDefault, &r.Enabled, &r.HasKey, &r.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (p *Postgres) OpsPlatformSetting(ctx context.Context, key string) (string, error) {
	var v string
	err := p.Pool.QueryRow(ctx, `SELECT value FROM "PlatformSetting" WHERE key=$1`, key).Scan(&v)
	if err != nil {
		return "", nil
	}
	return v, nil
}

func (p *Postgres) OpsLLMStats(ctx context.Context, since time.Time) (int, float64, int, error) {
	var calls, mocked int
	var cost float64
	err := p.Pool.QueryRow(ctx, `SELECT count(*), COALESCE(SUM("costUsd"),0), COALESCE(SUM(CASE WHEN mocked THEN 1 ELSE 0 END),0) FROM "LlmCallLog" WHERE "createdAt">=$1`, since).Scan(&calls, &cost, &mocked)
	return calls, cost, mocked, err
}

func (p *Postgres) OpsLLMGroup(ctx context.Context, by string, since time.Time) ([]struct {
	Key   string
	Count int
	Cost  float64
}, error) {
	col := "fn"
	if by == "source" {
		col = "source"
	}
	rows, err := p.Pool.Query(ctx, `SELECT `+col+`,count(*),COALESCE(SUM("costUsd"),0) FROM "LlmCallLog" WHERE "createdAt">=$1 GROUP BY `+col+` ORDER BY count(*) DESC`, since)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []struct {
		Key   string
		Count int
		Cost  float64
	}
	for rows.Next() {
		var r struct {
			Key   string
			Count int
			Cost  float64
		}
		if err := rows.Scan(&r.Key, &r.Count, &r.Cost); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (p *Postgres) OpsJobs(ctx context.Context, status string, since time.Time, take int) ([]OpsJobRow, error) {
	rows, err := p.Pool.Query(ctx, `SELECT id,name,track,status,detail,"startedAt","finishedAt","durationMs" FROM "JobRun" WHERE status=$1 AND "startedAt">=$2 ORDER BY "startedAt" DESC LIMIT $3`, status, since, take)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []OpsJobRow
	for rows.Next() {
		var r OpsJobRow
		if err := rows.Scan(&r.ID, &r.Name, &r.Track, &r.Status, &r.Detail, &r.StartedAt, &r.FinishedAt, &r.DurationMs); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (p *Postgres) OpsFailedJobCount(ctx context.Context, since time.Time) (int, error) {
	var n int
	err := p.Pool.QueryRow(ctx, `SELECT count(*) FROM "JobRun" WHERE status='failed' AND "startedAt">=$1`, since).Scan(&n)
	return n, err
}

func (p *Postgres) OpsFunnelEvents(ctx context.Context, since time.Time) ([]OpsFunnelEvent, error) {
	rows, err := p.Pool.Query(ctx, `SELECT name,COALESCE(meta,''),"visitorId","tenantId" FROM "FunnelEvent" WHERE "createdAt">=$1`, since)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []OpsFunnelEvent
	for rows.Next() {
		var e OpsFunnelEvent
		if err := rows.Scan(&e.Name, &e.Meta, &e.VisitorID, &e.TenantID); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

func (p *Postgres) OpsReferralCount(ctx context.Context, since time.Time) (int, error) {
	var n int
	err := p.Pool.QueryRow(ctx, `SELECT count(*) FROM "ReferralGrant" WHERE "createdAt">=$1`, since).Scan(&n)
	return n, err
}

func (p *Postgres) OpsNotedRuns(ctx context.Context, since time.Time, take int) ([]CollectionRunRow, error) {
	rows, err := p.Pool.Query(ctx, `SELECT "workspaceId",scope,platform,"targetName",channel,"ranAt","coveredFrom","coveredTo",items,created,updated,note FROM "CollectionRun" WHERE "ranAt">=$1 AND note IS NOT NULL ORDER BY "ranAt" DESC LIMIT $2`, since, take)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []CollectionRunRow
	for rows.Next() {
		var r CollectionRunRow
		if err := rows.Scan(&r.WorkspaceID, &r.Scope, &r.Platform, &r.TargetName, &r.Channel, &r.RanAt, &r.CoveredFrom, &r.CoveredTo, &r.Items, &r.Created, &r.Updated, &r.Note); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (p *Postgres) OpsRunCount(ctx context.Context, since time.Time) (int, error) {
	var n int
	err := p.Pool.QueryRow(ctx, `SELECT count(*) FROM "CollectionRun" WHERE "ranAt">=$1`, since).Scan(&n)
	return n, err
}

func (p *Postgres) OpsRules(ctx context.Context, take int) ([]OpsRuleRow, error) {
	rows, err := p.Pool.Query(ctx, `SELECT id,platform,field,selectors,anchors,status,version,"hitRate",source,note,"incidentId","reviewedBy","createdAt" FROM "ParserRule" ORDER BY platform ASC, field ASC, version DESC LIMIT $1`, take)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []OpsRuleRow
	for rows.Next() {
		var r OpsRuleRow
		if err := rows.Scan(&r.ID, &r.Platform, &r.Field, &r.Selectors, &r.Anchors, &r.Status, &r.Version, &r.HitRate, &r.Source, &r.Note, &r.IncidentID, &r.ReviewedBy, &r.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (p *Postgres) OpsIncidents(ctx context.Context, take int) ([]OpsIncidentRow, error) {
	rows, err := p.Pool.Query(ctx, `SELECT id,"workspaceId",platform,scope,field,status,"createdAt" FROM "ParserIncident" ORDER BY "createdAt" DESC LIMIT $1`, take)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []OpsIncidentRow
	for rows.Next() {
		var r OpsIncidentRow
		if err := rows.Scan(&r.ID, &r.WorkspaceID, &r.Platform, &r.Scope, &r.Field, &r.Status, &r.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (p *Postgres) OpsGapSteps(ctx context.Context, take int) ([]OpsGapRow, error) {
	rows, err := p.Pool.Query(ctx, `SELECT s.id,s.args,r.goal,r."workspaceId",s."createdAt" FROM "AgentStep" s JOIN "AgentRun" r ON r.id=s."runId" WHERE s.tool='report_capability_gap' AND s.kind='tool_call' ORDER BY s."createdAt" DESC LIMIT $1`, take)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []OpsGapRow
	for rows.Next() {
		var r OpsGapRow
		if err := rows.Scan(&r.ID, &r.Args, &r.Goal, &r.WorkspaceID, &r.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// ── Memory ──

func (m *Memory) OpsMember(_ context.Context, memberID string) (*OpsMemberRow, error) {
	for _, r := range m.OpsMembers {
		if r.ID == memberID {
			cp := r
			return &cp, nil
		}
	}
	return nil, nil
}

func (m *Memory) OpsSetPlatformAdmin(_ context.Context, memberID string) error {
	for i, r := range m.OpsMembers {
		if r.ID == memberID {
			m.OpsMembers[i].PlatformAdmin = true
		}
	}
	return nil
}

func (m *Memory) OpsTenants(_ context.Context, keyword string, take int) ([]OpsTenantRow, int, error) {
	var out []OpsTenantRow
	for _, t := range m.OpsTenantsSeed {
		if keyword != "" && !contains(t.Name, keyword) && !contains(t.ID, keyword) {
			continue
		}
		out = append(out, t)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	total := len(out)
	if len(out) > take {
		out = out[:take]
	}
	return out, total, nil
}

func contains(s, sub string) bool {
	return len(sub) == 0 || (len(s) >= len(sub) && indexOf(s, sub) >= 0)
}

func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}

func (m *Memory) OpsTenantMembers(_ context.Context, tenantID string) ([]OpsTenantMember, error) {
	var out []OpsTenantMember
	for _, mb := range m.Members {
		if mb.TenantID == tenantID {
			out = append(out, OpsTenantMember{ID: mb.ID, Name: mb.Name, Role: mb.Role, Status: mb.Status, Phone: mb.Phone})
		}
	}
	return out, nil
}

func (m *Memory) OpsAudit(_ context.Context, action string, take int) ([]OpsAuditRow, error) {
	var out []OpsAuditRow
	for _, r := range m.OpsAuditSeed {
		if action == "" || r.Action == action {
			out = append(out, r)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	if len(out) > take {
		out = out[:take]
	}
	return out, nil
}

func (m *Memory) OpsProviders(_ context.Context) ([]OpsProviderRow, error) {
	return m.OpsProvidersSeed, nil
}

func (m *Memory) OpsPlatformSetting(_ context.Context, key string) (string, error) {
	if m.OpsSettings == nil {
		return "", nil
	}
	return m.OpsSettings[key], nil
}

func (m *Memory) OpsLLMStats(_ context.Context, since time.Time) (int, float64, int, error) {
	calls, mocked := 0, 0
	var cost float64
	for _, c := range m.LlmCalls {
		if !c.CreatedAt.Before(since) {
			calls++
			cost += c.CostUsd
			if c.Mocked {
				mocked++
			}
		}
	}
	return calls, cost, mocked, nil
}

func (m *Memory) OpsLLMGroup(_ context.Context, by string, since time.Time) ([]struct {
	Key   string
	Count int
	Cost  float64
}, error) {
	agg := map[string]*struct {
		Key   string
		Count int
		Cost  float64
	}{}
	for _, c := range m.LlmCalls {
		if c.CreatedAt.Before(since) {
			continue
		}
		k := c.Fn
		if by == "source" {
			k = c.Source
		}
		g, ok := agg[k]
		if !ok {
			g = &struct {
				Key   string
				Count int
				Cost  float64
			}{Key: k}
			agg[k] = g
		}
		g.Count++
		g.Cost += c.CostUsd
	}
	var out []struct {
		Key   string
		Count int
		Cost  float64
	}
	for _, g := range agg {
		out = append(out, *g)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Count > out[j].Count })
	return out, nil
}

func (m *Memory) OpsJobs(_ context.Context, status string, since time.Time, take int) ([]OpsJobRow, error) {
	var out []OpsJobRow
	for _, jr := range m.JobRuns {
		if jr.Status == status && !jr.StartedAt.Before(since) {
			out = append(out, OpsJobRow{ID: jr.ID, Name: jr.Name, Track: jr.Track, Status: jr.Status, StartedAt: jr.StartedAt})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].StartedAt.After(out[j].StartedAt) })
	if len(out) > take {
		out = out[:take]
	}
	return out, nil
}

func (m *Memory) OpsFailedJobCount(_ context.Context, since time.Time) (int, error) {
	n := 0
	for _, jr := range m.JobRuns {
		if jr.Status == "failed" && !jr.StartedAt.Before(since) {
			n++
		}
	}
	return n, nil
}

func (m *Memory) OpsFunnelEvents(_ context.Context, since time.Time) ([]OpsFunnelEvent, error) {
	var out []OpsFunnelEvent
	for _, e := range m.OpsFunnel {
		if !e.At.Before(since) {
			out = append(out, e.Row)
		}
	}
	return out, nil
}

func (m *Memory) OpsReferralCount(_ context.Context, since time.Time) (int, error) {
	n := 0
	for _, t := range m.OpsReferrals {
		if !t.Before(since) {
			n++
		}
	}
	return n, nil
}

func (m *Memory) OpsNotedRuns(_ context.Context, since time.Time, take int) ([]CollectionRunRow, error) {
	var out []CollectionRunRow
	for _, r := range m.CollectionRuns {
		if r.Note != nil && !r.RanAt.Before(since) {
			out = append(out, r)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].RanAt.After(out[j].RanAt) })
	if len(out) > take {
		out = out[:take]
	}
	return out, nil
}

func (m *Memory) OpsRunCount(_ context.Context, since time.Time) (int, error) {
	n := 0
	for _, r := range m.CollectionRuns {
		if !r.RanAt.Before(since) {
			n++
		}
	}
	return n, nil
}

func (m *Memory) OpsRules(_ context.Context, take int) ([]OpsRuleRow, error) {
	out := append([]OpsRuleRow{}, m.OpsRulesSeed...)
	sort.Slice(out, func(i, j int) bool {
		if out[i].Platform != out[j].Platform {
			return out[i].Platform < out[j].Platform
		}
		if out[i].Field != out[j].Field {
			return out[i].Field < out[j].Field
		}
		return out[i].Version > out[j].Version
	})
	if len(out) > take {
		out = out[:take]
	}
	return out, nil
}

func (m *Memory) OpsIncidents(_ context.Context, take int) ([]OpsIncidentRow, error) {
	var out []OpsIncidentRow
	// Memory 的 MemParserIncident 只有指纹/状态/样本数（扩展域种子范围），平台等字段如实给空。
	for _, inc := range m.ParserIncidents {
		out = append(out, OpsIncidentRow{ID: inc.ID, Status: inc.Status})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	if len(out) > take {
		out = out[:take]
	}
	return out, nil
}

func (m *Memory) OpsGapSteps(_ context.Context, take int) ([]OpsGapRow, error) {
	var out []OpsGapRow
	for runID, steps := range m.AgentSteps {
		goal := ""
		if run, ok := m.AgentRuns[runID]; ok {
			goal = run.Goal
		}
		for _, st := range steps {
			if st.Tool == "report_capability_gap" && st.Kind == "tool_call" {
				out = append(out, OpsGapRow{ID: runID, Args: st.Args, Goal: goal})
			}
		}
	}
	if len(out) > take {
		out = out[:take]
	}
	return out, nil
}
