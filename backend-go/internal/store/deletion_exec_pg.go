package store

import "context"

// Postgres 注销执行：在一个事务里按 tenantId/workspaceId/accountId/memberId 列动态清行，最后清 Tenant。
// 只删带归属列的业务表；无归属列的全局表不动。此面由 api 层双闸（env+确认词+非生产默认）后才可达。
func (p *Postgres) ExecuteDeletion(ctx context.Context, tenantID, workspaceID, accountID, memberID string) (map[string]int, error) {
	tx, err := p.Pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	counts := map[string]int{}
	rows, err := tx.Query(ctx, `SELECT table_name, column_name FROM information_schema.columns WHERE table_schema=current_schema() AND column_name IN ('tenantId','workspaceId','accountId','memberId')`)
	if err != nil {
		return nil, err
	}
	type tc struct{ table, col string }
	var pairs []tc
	for rows.Next() {
		var pr tc
		if err := rows.Scan(&pr.table, &pr.col); err == nil {
			pairs = append(pairs, pr)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	vals := map[string]string{"tenantId": tenantID, "workspaceId": workspaceID, "accountId": accountID, "memberId": memberID}
	done := map[string]bool{}
	for _, pr := range pairs {
		if done[pr.table] || pr.table == "Tenant" || vals[pr.col] == "" {
			continue
		}
		done[pr.table] = true
		_, _ = tx.Exec(ctx, `SAVEPOINT del_tbl`)
		ct, err := tx.Exec(ctx, `DELETE FROM "`+pr.table+`" WHERE "`+pr.col+`"=$1`, vals[pr.col])
		if err != nil {
			_, _ = tx.Exec(ctx, `ROLLBACK TO SAVEPOINT del_tbl`)
		} else {
			_, _ = tx.Exec(ctx, `RELEASE SAVEPOINT del_tbl`)
			if ct.RowsAffected() > 0 {
				counts[pr.table] = int(ct.RowsAffected())
			}
		}
	}
	if tenantID != "" {
		ct, err := tx.Exec(ctx, `DELETE FROM "Tenant" WHERE id=$1`, tenantID)
		if err != nil {
			return nil, err
		}
		counts["Tenant"] = int(ct.RowsAffected())
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return counts, nil
}
