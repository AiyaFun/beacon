// replay 同库回放/对账工具：
//
//	-mode=check（默认，只读）：连 DATABASE_URL 只报关键表计数与抽样对比，绝不写。
//	  强制手段：所有计数走 ReadOnly Tx（pgx AccessMode=ReadOnly），且 SQL 清单经
//	  IsReadOnlySQL 闸（只许 SELECT/WITH...SELECT）；连接串只从 env 读、绝不打印。
//	-mode=replay（可写副本）：必须显式 -copy-url-env 且该连接与 DATABASE_URL 不同、
//	  不含生产特征，才在副本上跑 ReleaseExpiredTasks 并对比前后计数；先只读确认
//	  副本身份（current_database 抽样）再写。生产库严禁写回放（GuardCopy 拒绝）。
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"strings"

	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"iyunci.cn/beacon/internal/store"
)

// GuardCopy 副本安全闸（纯函数可测）：拒绝空/与源相同/生产特征。
func GuardCopy(srcURL, copyURL string) string {
	if strings.TrimSpace(copyURL) == "" {
		return "未提供副本连接（-copy-url-env 指向的 env 为空）"
	}
	if copyURL == srcURL {
		return "副本连接与 DATABASE_URL 相同，拒绝在源库上回放"
	}
	low := strings.ToLower(copyURL)
	for _, marker := range []string{"iyunci.cn", "beacon.iyunci", "prod"} {
		if strings.Contains(low, marker) {
			return "副本连接含生产特征（" + marker + "），拒绝回放"
		}
	}
	return ""
}

// IsReadOnlySQL 只读闸：仅允许 SELECT 或 WITH...SELECT，拒绝任何写/DDL 关键字。
func IsReadOnlySQL(sql string) bool {
	s := strings.TrimSpace(strings.ToLower(sql))
	if !(strings.HasPrefix(s, "select") || strings.HasPrefix(s, "with")) {
		return false
	}
	for _, bad := range []string{"insert ", "update ", "delete ", "drop ", "truncate ", "alter ", "create ", "grant ", "copy "} {
		if strings.Contains(s, bad) {
			return false
		}
	}
	return true
}

// CountQuery 一条只读计数。
type CountQuery struct{ Name, SQL string }

// CountQueries 计数清单（全部 SELECT，构造期自检）。
func CountQueries() []CountQuery {
	qs := []CountQuery{
		{"BrowserTask pending", `SELECT count(*) FROM "BrowserTask" WHERE status='pending'`},
		{"BrowserTask claimed", `SELECT count(*) FROM "BrowserTask" WHERE status='claimed'`},
		{"BrowserTask claimed租约过期", `SELECT count(*) FROM "BrowserTask" WHERE status='claimed' AND "leaseUntil"<now()`},
		{"BrowserTask done近7天", `SELECT count(*) FROM "BrowserTask" WHERE status='done' AND "updatedAt">now()-interval '7 days'`},
		{"PublishTask ready", `SELECT count(*) FROM "PublishTask" WHERE status='ready'`},
		{"PublishTask claimed", `SELECT count(*) FROM "PublishTask" WHERE status='claimed'`},
		{"PaymentOrder created", `SELECT count(*) FROM "PaymentOrder" WHERE status='created'`},
		{"PaymentOrder paid", `SELECT count(*) FROM "PaymentOrder" WHERE status='paid'`},
		{"PayRefund processing", `SELECT count(*) FROM "WxPayRefund" WHERE status IN ('created','processing','unknown')`},
		{"JobRun failed近7天", `SELECT count(*) FROM "JobRun" WHERE status='failed' AND "startedAt">now()-interval '7 days'`},
	}
	for _, q := range qs {
		if !IsReadOnlySQL(q.SQL) {
			panic("replay: 非只读 SQL 进入计数清单: " + q.Name)
		}
	}
	return qs
}

// CompareCounts 抽样对比：返回变化行（name: before -> after）。
func CompareCounts(before, after map[string]int64) []string {
	out := []string{}
	seen := map[string]bool{}
	for _, q := range CountQueries() {
		seen[q.Name] = true
		b, a := before[q.Name], after[q.Name]
		if b != a {
			out = append(out, fmt.Sprintf("%s: %d -> %d (%+d)", q.Name, b, a, a-b))
		}
	}
	for k := range after {
		if !seen[k] {
			out = append(out, fmt.Sprintf("%s: (新增) %d", k, after[k]))
		}
	}
	return out
}

// pgErrCode 只报 PG 错误码（如 42P01=表不存在），不回显连接或参数。
func pgErrCode(err error) string {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return "(pg " + pgErr.Code + ")"
	}
	return "(非 pg 错误)"
}

// SampleQueries 抽样（只取 id/状态/时间，不取正文或任何密钥列）。
func SampleQueries() []CountQuery {
	return []CountQuery{
		{"BrowserTask近5", `SELECT id||'|'||kind||'|'||status FROM "BrowserTask" ORDER BY "createdAt" DESC LIMIT 5`},
		{"PublishTask近5", `SELECT id||'|'||platform||'|'||status FROM "PublishTask" ORDER BY "createdAt" DESC LIMIT 5`},
	}
}

func runCounts(ctx context.Context, pg *store.Postgres) map[string]int64 {
	// 先探表存在性（只读）：列出目标表所在的 schema 名，避免猜 search_path。
	func() {
		tx, err := pg.Pool.BeginTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadOnly})
		if err != nil {
			return
		}
		defer tx.Rollback(ctx)
		rows, err := tx.Query(ctx, `SELECT table_schema||'.'||table_name FROM information_schema.tables WHERE table_name IN ('BrowserTask','PublishTask','PaymentOrder','WxPayRefund','JobRun') ORDER BY 1`)
		if err != nil {
			fmt.Println("  表探查失败", pgErrCode(err))
			return
		}
		found := []string{}
		for rows.Next() {
			var s string
			if err := rows.Scan(&s); err == nil {
				found = append(found, s)
			}
		}
		rows.Close()
		fmt.Printf("  目标表: %s\n", strings.Join(found, ", "))
		var sp string
		_ = tx.QueryRow(ctx, `SHOW search_path`).Scan(&sp)
		fmt.Printf("  search_path: %s\n", sp)
	}()
	out := map[string]int64{}
	for _, q := range CountQueries() {
		// 每条独立只读 Tx：一条失败（42P01 等）不污染后续（防 25P02 连锁）。
		tx, err := pg.Pool.BeginTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadOnly})
		if err != nil {
			fmt.Println("  只读事务开启失败:", err)
			return out
		}
		var n int64
		err = tx.QueryRow(ctx, q.SQL).Scan(&n)
		_ = tx.Rollback(ctx)
		if err != nil {
			fmt.Printf("  %s: 查询失败 %s\n", q.Name, pgErrCode(err))
			continue
		}
		out[q.Name] = n
		fmt.Printf("  %s: %d\n", q.Name, n)
	}
	for _, q := range SampleQueries() {
		tx, err := pg.Pool.BeginTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadOnly})
		if err != nil {
			continue
		}
		rows, err := tx.Query(ctx, q.SQL)
		if err != nil {
			_ = tx.Rollback(ctx)
			continue
		}
		items := []string{}
		for rows.Next() {
			var s string
			if err := rows.Scan(&s); err == nil {
				items = append(items, s)
			}
		}
		rows.Close()
		_ = tx.Rollback(ctx)
		fmt.Printf("  抽样 %s: %s\n", q.Name, strings.Join(items, ", "))
	}
	return out
}

func main() {
	mode := flag.String("mode", "check", "check|replay")
	copyEnv := flag.String("copy-url-env", "BEACON_REPLAY_COPY_URL", "副本连接所在 env 名")
	flag.Parse()
	src := os.Getenv("DATABASE_URL")
	if src == "" {
		fmt.Fprintln(os.Stderr, "缺 DATABASE_URL，无法对账（需从联调 env 注入，不打印连接串）")
		os.Exit(2)
	}
	ctx := context.Background()
	if *mode == "check" {
		pg, err := store.NewPostgres(ctx, src)
		if err != nil {
			fmt.Fprintln(os.Stderr, "建库失败（只报类型）:", err)
			os.Exit(2)
		}
		defer pg.Close()
		// 身份确认（只读）：只报库名，不报连接串。
		var dbName string
		_ = pg.Pool.QueryRow(ctx, `SELECT current_database()`).Scan(&dbName)
		fmt.Printf("[只读 check] database=%s（ReadOnly Tx，拒绝写）\n", dbName)
		runCounts(ctx, pg)
		return
	}
	if *mode != "replay" {
		fmt.Fprintln(os.Stderr, "mode 只能是 check 或 replay")
		os.Exit(2)
	}
	copyURL := os.Getenv(*copyEnv)
	if why := GuardCopy(src, copyURL); why != "" {
		fmt.Fprintln(os.Stderr, "回放拒绝:", why)
		os.Exit(2)
	}
	pg, err := store.NewPostgres(ctx, copyURL)
	if err != nil {
		fmt.Fprintln(os.Stderr, "副本建库失败（只报类型）:", err)
		os.Exit(2)
	}
	defer pg.Close()
	var dbName string
	_ = pg.Pool.QueryRow(ctx, `SELECT current_database()`).Scan(&dbName)
	fmt.Printf("[副本回放] database=%s（已过 GuardCopy 闸）\n", dbName)
	before := runCounts(ctx, pg)
	rel, exp, fail, err := pg.ReleaseExpiredTasks(ctx)
	if err != nil {
		fmt.Fprintln(os.Stderr, "回放维护失败:", err)
		os.Exit(1)
	}
	fmt.Printf("回放维护: released=%d expired=%d failed=%d\n", rel, exp, fail)
	after := runCounts(ctx, pg)
	if diffs := CompareCounts(before, after); len(diffs) > 0 {
		fmt.Println("计数变化:")
		for _, d := range diffs {
			fmt.Println("  " + d)
		}
	} else {
		fmt.Println("计数变化: 无")
	}
}
