package store

import (
	"context"
	"errors"
	"fmt"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"net/url"
	"strings"
	"time"
)

type Postgres struct {
	Pool *pgxpool.Pool
	// MasterKey/Prod 供 bot secrets 解密（由 cmd/server 从 config 注入），绝不打日志。
	MasterKey string
	Prod      bool
}

func NewPostgres(ctx context.Context, databaseURL string) (*Postgres, error) {
	if strings.HasPrefix(databaseURL, "file:") {
		return nil, errors.New("DATABASE_URL 是 SQLite(file:)，Go 一期只支持 Postgres；整机版暂留 Next")
	}
	schema := ""
	clean := databaseURL
	if u, err := url.Parse(databaseURL); err == nil {
		schema = u.Query().Get("schema")
		q := u.Query()
		q.Del("schema")
		q.Del("pgbouncer")
		u.RawQuery = q.Encode()
		clean = u.String()
	}
	cfg, err := pgxpool.ParseConfig(clean)
	if err != nil {
		return nil, err
	}
	if schema != "" {
		cfg.ConnConfig.RuntimeParams["search_path"] = schema
		// Supabase/pgbouncer transaction 模式会忽略 startup 的 RuntimeParams，
		// 实测 search_path 仍为 "$user",public 导致 beacon schema 表 42P01；
		// 每条新连接 AfterConnect 用参数化 set_config 兜底（防真库查不到表）。
		cfg.AfterConnect = func(ctx context.Context, conn *pgx.Conn) error {
			_, err := conn.Exec(ctx, `SELECT set_config('search_path', $1, false)`, schema+",public")
			return err
		}
	}
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, err
	}
	// Prisma @updatedAt 列在 PG 中无 DEFAULT now()，补齐默认值防纯 Go 侧 INSERT 漏传 updatedAt 报 23502
	if rows, qerr := pool.Query(ctx, `SELECT table_schema, table_name FROM information_schema.columns WHERE column_name = 'updatedAt' AND column_default IS NULL AND table_schema NOT IN ('pg_catalog', 'information_schema')`); qerr == nil {
		type tbl struct{ schema, name string }
		var tbls []tbl
		for rows.Next() {
			var t tbl
			if rows.Scan(&t.schema, &t.name) == nil {
				tbls = append(tbls, t)
			}
		}
		rows.Close()
		for _, t := range tbls {
			_, _ = pool.Exec(ctx, fmt.Sprintf(`ALTER TABLE %q.%q ALTER COLUMN "updatedAt" SET DEFAULT now()`, t.schema, t.name))
		}
	}
	return &Postgres{Pool: pool}, nil
}

// RunMigrations 幂等执行增量数据结构升级（如云磁统一账号 accountId）
func (p *Postgres) RunMigrations(ctx context.Context) error {
	migrations := []string{
		`ALTER TABLE "Member" ADD COLUMN IF NOT EXISTS "accountId" TEXT`,
		`CREATE UNIQUE INDEX IF NOT EXISTS "Member_accountId_key" ON "Member"("accountId")`,
	}
	for _, sql := range migrations {
		if _, err := p.Pool.Exec(ctx, sql); err != nil {
			return fmt.Errorf("migration exec failed [%s]: %w", sql, err)
		}
	}
	return nil
}
func (p *Postgres) Close()                         { p.Pool.Close() }
func (p *Postgres) Ping(ctx context.Context) error { return p.Pool.Ping(ctx) }
func (p *Postgres) ResolveIngestByHashOrPlain(ctx context.Context, hash, plain string) (*IngestAuth, error) {
	// ① IngestToken 按 tokenHash ② 按 token 明文兜底 ③ Workspace.ingestToken legacy；已吊销直接拒（不走兜底，与 TS 顺序一致）
	type row struct {
		id, wsID, tenantID, name string
		revoked                  *time.Time
		legacy                   bool
	}
	q := `SELECT t.id,w.id,w."tenantId",w.name,t."revokedAt" FROM "IngestToken" t JOIN "Workspace" w ON w.id=t."workspaceId" JOIN "Tenant" tn ON tn.id=w."tenantId" WHERE (t."tokenHash"=$1 OR t.token=$2) AND COALESCE(tn.status,'active')='active' LIMIT 1`
	var r row
	err := p.Pool.QueryRow(ctx, q, hash, plain).Scan(&r.id, &r.wsID, &r.tenantID, &r.name, &r.revoked)
	if err == nil {
		if r.revoked != nil {
			return nil, nil
		}
		return &IngestAuth{Workspace: Workspace{ID: r.wsID, TenantID: r.tenantID, Name: r.name}, TokenID: &r.id}, nil
	}
	// legacy
	var wsID, tenantID, name string
	err = p.Pool.QueryRow(ctx, `SELECT w.id,w."tenantId",w.name FROM "Workspace" w JOIN "Tenant" tn ON tn.id=w."tenantId" WHERE w."ingestToken"=$1 AND COALESCE(tn.status,'active')='active'`, plain).Scan(&wsID, &tenantID, &name)
	if err != nil {
		return nil, nil
	}
	return &IngestAuth{Workspace: Workspace{ID: wsID, TenantID: tenantID, Name: name}, Legacy: true}, nil
}
func (p *Postgres) ResolveAPIToken(ctx context.Context, plain string) (*APIPrincipal, error) {
	var pr APIPrincipal
	var revoked *time.Time
	err := p.Pool.QueryRow(ctx, `SELECT t.id,t."memberId",COALESCE(m.name,''),COALESCE(m.role,''),COALESCE(m.status,''),m."tenantId",t."revokedAt" FROM "ApiToken" t JOIN "Member" m ON m.id=t."memberId" JOIN "Tenant" tn ON tn.id=m."tenantId" WHERE t.token=$1 AND COALESCE(tn.status,'active')='active'`, plain).Scan(&pr.TokenID, &pr.MemberID, &pr.MemberName, &pr.Role, &pr.Status, &pr.TenantID, &revoked)
	if err != nil || revoked != nil {
		return nil, nil
	}
	// 工作区/账号取该租户最早一个（与 TS resolveApiToken 一致，不允许调用方指定）
	err = p.Pool.QueryRow(ctx, `SELECT w.id,COALESCE((SELECT a.id FROM "CreatorAccount" a WHERE a."workspaceId"=w.id ORDER BY a."createdAt" ASC LIMIT 1),'') FROM "Workspace" w WHERE w."tenantId"=$1 ORDER BY w."createdAt" ASC LIMIT 1`, pr.TenantID).Scan(&pr.WorkspaceID, &pr.AccountID)
	if err != nil || pr.WorkspaceID == "" || pr.AccountID == "" {
		return nil, nil
	}
	return &pr, nil
}
func (p *Postgres) ListCompetitors(ctx context.Context, ws string) ([]Competitor, error) {
	rows, err := p.Pool.Query(ctx, `SELECT c.id,COALESCE(c.platform,''),COALESCE(c.handle,''),COALESCE(c.name,''),c."lastCrawledAt" FROM "WatchlistItem" wi JOIN "CompetitorAccount" c ON c.id=wi."competitorId" WHERE wi."workspaceId"=$1 ORDER BY wi."addedAt" ASC`, ws)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Competitor
	for rows.Next() {
		var c Competitor
		if err := rows.Scan(&c.ID, &c.Platform, &c.Handle, &c.Name, &c.LastCrawledAt); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}
func (p *Postgres) ListAccounts(ctx context.Context, ws string) ([]Account, error) {
	rows, err := p.Pool.Query(ctx, `SELECT id,COALESCE(name,''),COALESCE(platform,''),COALESCE(handle,''),COALESCE(status,'active') FROM "CreatorAccount" WHERE "workspaceId"=$1 ORDER BY status ASC,"createdAt" ASC`, ws)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Account
	for rows.Next() {
		var a Account
		if err := rows.Scan(&a.ID, &a.Name, &a.Platform, &a.Handle, &a.Status); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}
func (p *Postgres) ListRuns(ctx context.Context, ws string, limit int) ([]Run, error) {
	rows, err := p.Pool.Query(ctx, `SELECT id,COALESCE(goal,''),COALESCE(status,''),COALESCE(answer,''),COALESCE(error,''),"createdAt" FROM "AgentRun" WHERE "workspaceId"=$1 ORDER BY "createdAt" DESC LIMIT $2`, ws, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Run
	for rows.Next() {
		var r Run
		if err := rows.Scan(&r.ID, &r.Goal, &r.Status, &r.Answer, &r.Error, &r.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
func (p *Postgres) GetRun(ctx context.Context, ws, id string) (*Run, error) {
	var r Run
	err := p.Pool.QueryRow(ctx, `SELECT id,COALESCE(goal,''),COALESCE(status,''),COALESCE(answer,''),COALESCE(error,''),"createdAt" FROM "AgentRun" WHERE "workspaceId"=$1 AND id=$2`, ws, id).Scan(&r.ID, &r.Goal, &r.Status, &r.Answer, &r.Error, &r.CreatedAt)
	if err != nil {
		return nil, nil
	}
	return &r, nil
}
func (p *Postgres) CancelRun(ctx context.Context, ws, id string) (*Run, error) {
	_, err := p.Pool.Exec(ctx, `UPDATE "AgentRun" SET status='cancelled' WHERE "workspaceId"=$1 AND id=$2 AND status NOT IN ('done','failed','cancelled')`, ws, id)
	if err != nil {
		return nil, err
	}
	return p.GetRun(ctx, ws, id)
}
func (p *Postgres) GetBrowserTask(ctx context.Context, ws, id string) (*BrowserTask, error) {
	var t BrowserTask
	err := p.Pool.QueryRow(ctx, `SELECT id,kind,status,origin,result,error,"createdAt","updatedAt","expiresAt" FROM "BrowserTask" WHERE "workspaceId"=$1 AND id=$2`, ws, id).Scan(&t.ID, &t.Kind, &t.Status, &t.Origin, &t.Result, &t.Error, &t.CreatedAt, &t.UpdatedAt, &t.ExpiresAt)
	if err != nil {
		return nil, nil
	}
	return &t, nil
}
func (p *Postgres) ClaimPublishTasks(ctx context.Context, ws, claimer, platform string, limit int) ([]PublishTask, error) {
	// 批5防双发：单条原子 UPDATE 领取（CTE + FOR UPDATE SKIP LOCKED），后到者领不到同一条；
	// 与 TS 的先查后写不同（TS 无乐观锁、后写者赢），Go 侧按二号对照结论补锁。
	rows, err := p.Pool.Query(ctx, `WITH picked AS (
		SELECT t.id FROM "PublishTask" t JOIN "PublishPlan" pl ON pl.id=t."planId"
		WHERE pl."workspaceId"=$1 AND pl.status='open' AND t.channel='extension' AND t.status IN ('ready','filled')
		  AND ($2='' OR t.platform=$2) AND (t."leaseUntil" IS NULL OR t."leaseUntil"<now() OR t."claimedBy"=$3)
		ORDER BY t."createdAt" ASC LIMIT $4 FOR UPDATE OF t SKIP LOCKED)
		UPDATE "PublishTask" t SET "claimedBy"=$3, "leaseUntil"=now()+interval '30 minutes'
		FROM picked WHERE t.id=picked.id
		RETURNING t.id, t.platform, t.status, t.title, t.content, t.extra`, ws, platform, claimer, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []PublishTask
	for rows.Next() {
		var t PublishTask
		if err := rows.Scan(&t.ID, &t.Platform, &t.Status, &t.Title, &t.Content, &t.Extra); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}
func (p *Postgres) PeekPublishTasks(ctx context.Context, ws, platform string, limit int) ([]PublishTask, error) {
	rows, err := p.Pool.Query(ctx, `SELECT t.id, t.platform, t.status, t.title, t.content, t.extra
		FROM "PublishTask" t JOIN "PublishPlan" pl ON pl.id=t."planId"
		WHERE pl."workspaceId"=$1 AND pl.status='open' AND t.channel='extension' AND t.status IN ('ready','filled')
		  AND ($2='' OR t.platform=$2)
		ORDER BY t."createdAt" ASC LIMIT $3`, ws, platform, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []PublishTask
	for rows.Next() {
		var t PublishTask
		if err := rows.Scan(&t.ID, &t.Platform, &t.Status, &t.Title, &t.Content, &t.Extra); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}
func (p *Postgres) ApplyPublishReceipt(ctx context.Context, ws, taskID, status string, url, errText *string) error {
	// 状态校验（批5防双发）：只允许 ready/filled -> filled/published/failed；已 published 再回 published 幂等放行，其余迟到回执拒绝。
	// publishedUrl 用 COALESCE 保留已有链接，防止不含链接的重复回执把它抹空。
	tag, err := p.Pool.Exec(ctx, `UPDATE "PublishTask" t SET status=$3, "publishedUrl"=COALESCE($4, t."publishedUrl"), error=$5, "filledAt"=CASE WHEN $3='filled' THEN now() ELSE t."filledAt" END, "publishedAt"=CASE WHEN $3='published' THEN now() ELSE t."publishedAt" END FROM "PublishPlan" pl WHERE pl.id=t."planId" AND pl."workspaceId"=$1 AND t.id=$2 AND (t.status IN ('ready','filled') OR ($3='published' AND t.status='published'))`, ws, taskID, status, url, errText)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("not found")
	}
	return nil
}
func (p *Postgres) ClaimBrowserTask(ctx context.Context, ws, claimer string, kinds []string) (*BrowserTask, error) {
	// 乐观锁领取（对位 TS claimNextTask）：FOR UPDATE SKIP LOCKED 选一条 pending，
	// 同事务置 claimed+15 分钟租约+attempts+1，后到者领不到同一条（防双领）。
	var t BrowserTask
	q := `WITH nxt AS (SELECT id FROM "BrowserTask" WHERE "workspaceId"=$1 AND status='pending' AND "expiresAt">now()`
	args := []any{ws, claimer}
	if len(kinds) > 0 {
		q += ` AND kind = ANY($3)`
		args = append(args, kinds)
	}
	q += ` ORDER BY "createdAt" ASC LIMIT 1 FOR UPDATE SKIP LOCKED) UPDATE "BrowserTask" b SET status='claimed',"claimedBy"=$2,"claimedAt"=now(),"leaseUntil"=now()+interval '15 minutes',attempts=b.attempts+1,"updatedAt"=now() FROM nxt WHERE b.id=nxt.id RETURNING b.id,b.kind,b.status,b.origin,b.result,b.error,b."createdAt",b."updatedAt",b."expiresAt"`
	err := p.Pool.QueryRow(ctx, q, args...).Scan(&t.ID, &t.Kind, &t.Status, &t.Origin, &t.Result, &t.Error, &t.CreatedAt, &t.UpdatedAt, &t.ExpiresAt)
	if err != nil {
		return nil, nil
	}
	return &t, nil
}
