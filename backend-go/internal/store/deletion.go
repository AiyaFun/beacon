package store

// 注销预览的数据面：租户信息 + 其他成员 + 36 项计数（与 lib/account/inventory 同口径）。
// 执行注销（级联删除）不在此面：保留闸门，见 api 标注。

import (
	"context"
	"time"

	"iyunci.cn/beacon/internal/account"
)

type DeletionPlanData struct {
	Plan          string
	PlanExpiresAt *time.Time
	Others        []account.MemberLite
	Counts        map[string]int
}

// DeletionStore 注销预览查库面（PG/内存双实现）。
type DeletionStore interface {
	DeletionPlanData(ctx context.Context, tenantID, memberID string) (*DeletionPlanData, error)
}

// DeletionExecutor 注销执行面（批4）：生产默认由 api 层双闸关闭，本接口只在闸开时被调用。
type DeletionExecutor interface {
	ExecuteDeletion(ctx context.Context, tenantID, workspaceID, accountID, memberID string) (map[string]int, error)
}
