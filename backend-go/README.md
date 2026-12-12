# beacon-go（Go 重写，第 0+1 期 + 第一批对外接口）

本地运行（不部署、不切流）：
```bash
cd backend-go
go vet ./... && go test ./...
DATABASE_URL='postgres://...' BEACON_EDITION=appliance go run ./cmd/server   # 默认 :3071，可用 BEACON_GO_PORT 改
# 无 DATABASE_URL 时用内存 store 冒烟（令牌为空，仅验框架）
```

- 只引一个第三方驱动：`github.com/jackc/pgx/v5`（直连同一 Postgres，不迁数据、不改 schema）。
- 路由仿 cube `internal/api`：标准库 net/http + 自研轻路由 `r.Add(method, pattern, handler)`。
- 未迁接口一律 501 `code:"not_migrated"`，支付未迁时 503 fail-closed，绝不假装成功。
- 完成度与契约对齐清单见 `../docs/Beacon-Go重写方案.md` 的「实施进度」。
