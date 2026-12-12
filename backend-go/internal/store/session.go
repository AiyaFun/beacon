package store

import (
	"context"
	"time"
)

type Session struct {
	MemberID, TenantID, WorkspaceID, AccountID, MemberName, Role, Plan, PlatformUID string
}
type Notification struct {
	ID        string    `json:"id"`
	Kind      string    `json:"kind"`
	Title     string    `json:"title"`
	Body      string    `json:"body"`
	Link      *string   `json:"link"`
	Read      bool      `json:"read"`
	CreatedAt time.Time `json:"createdAt"`
}

type SessionStore interface {
	ResolveSession(ctx context.Context, token, preferredAccountID string) (*Session, error)
	ListNotifications(ctx context.Context, workspaceID, memberID string, take int) ([]Notification, int, error)
	MarkNotificationsRead(ctx context.Context, workspaceID string, id *string) error
}
