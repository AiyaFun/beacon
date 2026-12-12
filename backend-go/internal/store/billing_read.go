package store

import (
	"context"
	"time"
)

func (p *Postgres) BillingUsage(ctx context.Context, tenantID string, monthStart time.Time, days []time.Time) (*BillingUsage, error) {
	u := &BillingUsage{}
	rows, err := p.Pool.Query(ctx, `SELECT fn, count(*) FROM "LlmCallLog" WHERE "tenantId"=$1 AND mocked=false AND "createdAt">=$2 GROUP BY fn ORDER BY count(*) DESC`, tenantID, monthStart)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var row struct {
			Fn    string
			Count int
		}
		if err := rows.Scan(&row.Fn, &row.Count); err != nil {
			return nil, err
		}
		u.ByFn = append(u.ByFn, row)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, d := range days {
		var c int
		if err := p.Pool.QueryRow(ctx, `SELECT count(*) FROM "LlmCallLog" WHERE "tenantId"=$1 AND mocked=false AND "createdAt">=$2 AND "createdAt"<$3`, tenantID, d, d.Add(24*time.Hour)).Scan(&c); err != nil {
			return nil, err
		}
		u.Last7Days = append(u.Last7Days, struct {
			Label string `json:"label"`
			Count int    `json:"count"`
		}{Label: d.Format("1/2"), Count: c})
	}
	return u, nil
}

func (p *Postgres) BillingValueReceipt(ctx context.Context, accountID, workspaceID string, monthStart time.Time) (*BillingValue, error) {
	v := &BillingValue{}
	count := func(q string, args ...any) (int, error) {
		var c int
		err := p.Pool.QueryRow(ctx, q, args...).Scan(&c)
		return c, err
	}
	var err error
	if v.Recommended, err = count(`SELECT count(*) FROM "TopicIdea" WHERE "accountId"=$1 AND "createdAt">=$2`, accountID, monthStart); err != nil {
		return nil, err
	}
	if v.Adopted, err = count(`SELECT count(*) FROM "TopicIdea" WHERE "accountId"=$1 AND "createdAt">=$2 AND state IN ('accepted','drafting','published')`, accountID, monthStart); err != nil {
		return nil, err
	}
	if v.Drafts, err = count(`SELECT count(*) FROM "Draft" WHERE "accountId"=$1 AND "createdAt">=$2`, accountID, monthStart); err != nil {
		return nil, err
	}
	if v.Published, err = count(`SELECT count(*) FROM "PublishRecord" WHERE "accountId"=$1 AND "publishedAt">=$2`, accountID, monthStart); err != nil {
		return nil, err
	}
	if v.Blocked, err = count(`SELECT count(*) FROM "ComplianceCheck" cc JOIN "Draft" d ON d.id=cc."draftId" WHERE cc."riskLevel"='block' AND cc."checkedAt">=$1 AND d."accountId"=$2`, monthStart, accountID); err != nil {
		return nil, err
	}
	if v.Derived, err = count(`SELECT count(*) FROM "Draft" WHERE "accountId"=$1 AND "createdAt">=$2 AND "parentDraftId" IS NOT NULL`, accountID, monthStart); err != nil {
		return nil, err
	}
	if v.Memories, err = count(`SELECT count(*) FROM "MemoryEntry" WHERE "workspaceId"=$1 AND "createdAt">=$2`, workspaceID, monthStart); err != nil {
		return nil, err
	}
	v.Total = v.Recommended + v.Adopted + v.Drafts + v.Published + v.Blocked + v.Derived + v.Memories
	return v, nil
}

func (m *Memory) BillingUsage(_ context.Context, _ string, _ time.Time, days []time.Time) (*BillingUsage, error) {
	u := &BillingUsage{}
	for _, d := range days {
		u.Last7Days = append(u.Last7Days, struct {
			Label string `json:"label"`
			Count int    `json:"count"`
		}{Label: d.Format("1/2"), Count: 0})
	}
	return u, nil
}

func (m *Memory) BillingValueReceipt(_ context.Context, _, _ string, _ time.Time) (*BillingValue, error) {
	return &BillingValue{}, nil
}
