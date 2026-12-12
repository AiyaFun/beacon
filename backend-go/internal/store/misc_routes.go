package store

// 残留 API 前缀承接数据面（纯 Go 收尾 B）：/api/track、/api/runs/active、/api/media/{id}。

import (
	"context"
	"time"
)

type ActiveRun struct {
	Kind, ID, Title, RawStatus, Detail, Href, MemberID, MemberName string
	UpdatedAt                                                      time.Time
	LeaseUntil                                                     *time.Time
	Attempts                                                       int
}

type MiscRoutes interface {
	FunnelInsert(ctx context.Context, name, path, meta, visitorID, day string) error
	MediaRead(ctx context.Context, workspaceID, id string) (data []byte, mime string, encrypted, found bool, err error)
	RunsActive(ctx context.Context, workspaceID string) ([]ActiveRun, error)
}

func (p *Postgres) FunnelInsert(ctx context.Context, name, path, meta, visitorID, day string) error {
	var v any
	if visitorID != "" {
		v = visitorID
	}
	_, err := p.Pool.Exec(ctx, `INSERT INTO "FunnelEvent"(id,name,path,meta,"visitorId",day) VALUES($1,$2,$3,$4,$5,$6)`, newCUIDish(), name, path, meta, v, day)
	return err
}

func (p *Postgres) MediaRead(ctx context.Context, workspaceID, id string) ([]byte, string, bool, bool, error) {
	var data []byte
	var mime string
	var enc bool
	err := p.Pool.QueryRow(ctx, `SELECT data,mime,encrypted FROM "MediaAsset" WHERE id=$1 AND "workspaceId"=$2`, id, workspaceID).Scan(&data, &mime, &enc)
	if err != nil {
		return nil, "", false, false, nil
	}
	return data, mime, enc, true, nil
}

func (p *Postgres) RunsActive(ctx context.Context, workspaceID string) ([]ActiveRun, error) {
	var out []ActiveRun
	// agent
	rows, err := p.Pool.Query(ctx, `SELECT r.id,r.goal,r.status,COALESCE(r.error,''),r.steps,COALESCE(r."memberId",''),COALESCE(m.name,''),r."updatedAt" FROM "AgentRun" r LEFT JOIN "Member" m ON m.id=r."memberId" WHERE r."workspaceId"=$1 ORDER BY r."updatedAt" DESC LIMIT 8`, workspaceID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var r ActiveRun
		var steps int
		if err := rows.Scan(&r.ID, &r.Title, &r.RawStatus, &r.Detail, &steps, &r.MemberID, &r.MemberName, &r.UpdatedAt); err != nil {
			rows.Close()
			return nil, err
		}
		r.Kind = "agent"
		r.Href = "/assistant?run=" + r.ID
		_ = steps
		out = append(out, r)
	}
	rows.Close()
	// workflow
	wrows, err := p.Pool.Query(ctx, `SELECT r.id,COALESCE(t.name,''),r.status,r."stepIndex",COALESCE(r.error,''),r."updatedAt" FROM "WorkflowRun" r LEFT JOIN "WorkflowTemplate" t ON t.id=r."templateId" WHERE r."workspaceId"=$1 ORDER BY r."updatedAt" DESC LIMIT 8`, workspaceID)
	if err != nil {
		return nil, err
	}
	for wrows.Next() {
		var r ActiveRun
		var step int
		if err := wrows.Scan(&r.ID, &r.Title, &r.RawStatus, &step, &r.Detail, &r.UpdatedAt); err != nil {
			wrows.Close()
			return nil, err
		}
		r.Kind = "workflow"
		r.Href = "/runs"
		if r.Title == "" {
			r.Title = "（这个智能体已经被删了）"
		}
		out = append(out, r)
	}
	wrows.Close()
	// publish tasks via plan join
	prows, err := p.Pool.Query(ctx, `SELECT t.id,t.title,t.platform,t.status,COALESCE(t.error,''),t."updatedAt" FROM "PublishTask" t JOIN "PublishPlan" pl ON pl.id=t."planId" WHERE pl."workspaceId"=$1 ORDER BY t."updatedAt" DESC LIMIT 8`, workspaceID)
	if err != nil {
		return nil, err
	}
	for prows.Next() {
		var r ActiveRun
		var platform string
		if err := prows.Scan(&r.ID, &r.Title, &platform, &r.RawStatus, &r.Detail, &r.UpdatedAt); err != nil {
			prows.Close()
			return nil, err
		}
		r.Kind = "publish"
		r.Title = r.Title + " → " + platform
		r.Href = "/publish"
		out = append(out, r)
	}
	prows.Close()
	// browser tasks
	brows, err := p.Pool.Query(ctx, `SELECT id,kind,status,COALESCE(result,''),COALESCE(error,''),attempts,"leaseUntil","updatedAt" FROM "BrowserTask" WHERE "workspaceId"=$1 ORDER BY "updatedAt" DESC LIMIT 8`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer brows.Close()
	for brows.Next() {
		var r ActiveRun
		var result string
		if err := brows.Scan(&r.ID, &r.Title, &r.RawStatus, &result, &r.Detail, &r.Attempts, &r.LeaseUntil, &r.UpdatedAt); err != nil {
			return nil, err
		}
		r.Kind = "browser"
		r.Href = "/runs"
		if r.Detail == "" {
			r.Detail = result
		}
		out = append(out, r)
	}
	return out, brows.Err()
}

// Memory 侧（单测）：无数据返回空，接口完整。
func (m *Memory) FunnelInsert(context.Context, string, string, string, string, string) error {
	return nil
}
func (m *Memory) MediaRead(context.Context, string, string) ([]byte, string, bool, bool, error) {
	return nil, "", false, false, nil
}
func (m *Memory) RunsActive(context.Context, string) ([]ActiveRun, error) { return nil, nil }
