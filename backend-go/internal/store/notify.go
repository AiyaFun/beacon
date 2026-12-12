package store

import (
	"context"
	"time"
)

// NotificationRow 站内通知一行（对位 Prisma Notification）。
type NotificationRow struct {
	ID, WorkspaceID string
	AccountID       *string
	MemberID        *string
	Kind            string
	RefID           *string
	Title, Body     string
	Link            *string
	CreatedAt       time.Time
}

// NotifyStore 通知写面：Once=true 时按 (workspace,kind,refId) 先查再写（防重复提醒）。
type NotifyStore interface {
	CreateNotification(ctx context.Context, row NotificationRow, once bool) error
}
