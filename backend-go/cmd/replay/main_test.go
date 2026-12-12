package main

import "testing"

func TestGuardCopy(t *testing.T) {
	if GuardCopy("postgres://a/db", "") == "" {
		t.Fatal("空副本应拒")
	}
	if GuardCopy("postgres://a/db", "postgres://a/db") == "" {
		t.Fatal("同源应拒")
	}
	if GuardCopy("postgres://a/db", "postgres://beacon.iyunci.cn/db") == "" {
		t.Fatal("生产特征应拒")
	}
	if GuardCopy("postgres://a/db", "postgres://localhost/copy") != "" {
		t.Fatal("正常副本应放行")
	}
}

func TestIsReadOnlySQL(t *testing.T) {
	if !IsReadOnlySQL(`SELECT count(*) FROM "BrowserTask"`) {
		t.Fatal("SELECT 应放行")
	}
	for _, bad := range []string{`UPDATE "BrowserTask" SET status='x'`, `DELETE FROM "BrowserTask"`, `WITH x AS (DELETE FROM t RETURNING *) SELECT * FROM x`, `DROP TABLE t`} {
		if IsReadOnlySQL(bad) {
			t.Fatalf("写 SQL 应拒绝: %s", bad)
		}
	}
}

func TestCountQueriesAllReadOnly(t *testing.T) {
	for _, q := range CountQueries() {
		if !IsReadOnlySQL(q.SQL) {
			t.Fatalf("计数 SQL 非只读: %s", q.Name)
		}
	}
	if len(CountQueries()) < 8 {
		t.Fatal("计数清单过少")
	}
}

func TestCompareCounts(t *testing.T) {
	d := CompareCounts(map[string]int64{"BrowserTask pending": 3}, map[string]int64{"BrowserTask pending": 1})
	if len(d) != 1 {
		t.Fatalf("应报 1 处变化, got %v", d)
	}
	if len(CompareCounts(map[string]int64{}, map[string]int64{})) != 0 {
		t.Fatal("无变化应为空")
	}
}
