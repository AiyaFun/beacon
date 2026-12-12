package store

import (
	"context"
	"time"
)

type MemberRecord struct {
	ID           string    `json:"id"`
	TenantID     string    `json:"tenantId"`
	Name         string    `json:"name"`
	Phone        *string   `json:"phone"`
	Role         string    `json:"role"`
	Status       string    `json:"status"`
	CreatedAt    time.Time `json:"createdAt"`
	OaIdentity   *string   `json:"-"`
	WechatOpenID *string   `json:"-"`
	AccountID    *string   `json:"accountId,omitempty"`
}

type InviteRecord struct {
	ID         string    `json:"id"`
	TenantID   string    `json:"tenantId"`
	Phone      *string   `json:"phone"`
	Role       string    `json:"role"`
	Token      string    `json:"token"`
	InvitedBy  string    `json:"invitedBy"`
	Status     string    `json:"status"`
	ExpiresAt  time.Time `json:"expiresAt"`
	CreatedAt  time.Time `json:"createdAt"`
	OaIdentity *string   `json:"-"`
}

// MemberStore 对应 TS members/actions.ts 的全部数据操作。
type MemberStore interface {
	ListMembers(ctx context.Context, tenantID string) ([]MemberRecord, error)
	ListPendingInvites(ctx context.Context, tenantID string) ([]InviteRecord, error)
	// ExpirePendingInvites 与 TS 成员页首屏清扫一致：过期 pending 落 expired。
	ExpirePendingInvites(ctx context.Context, tenantID string) error
	FindMemberByPhone(ctx context.Context, phone string) (*MemberRecord, error)
	FindPendingInviteByPhone(ctx context.Context, tenantID, phone string) (*InviteRecord, error)
	CreateInvite(ctx context.Context, inv InviteRecord) error
	RevokeInvite(ctx context.Context, tenantID, id string) (bool, error)
	GetMember(ctx context.Context, tenantID, memberID string) (*MemberRecord, error)
	UpdateMemberRole(ctx context.Context, memberID, role string) error
	// UpdateMemberStatus 停用时同事务删会话（PG 版）；内存版删 Sessions 中该成员会话。
	UpdateMemberStatus(ctx context.Context, memberID, status string) error
	DeleteMember(ctx context.Context, memberID string) error
	// CreateLoginTicket 借 VerificationCode 表（purpose=local-login, phone=local-login:<memberId>），与 TS 一致。
	CreateLoginTicket(ctx context.Context, memberID, ticket string, expiresAt time.Time) error
	// 云磁统一账号中心（accountID）绑定与同步
	FindMemberByAccountID(ctx context.Context, accountID string) (*MemberRecord, error)
	FindMemberByWechatOpenID(ctx context.Context, openID string) (*MemberRecord, error)
	SetMemberAccountID(ctx context.Context, memberID, accountID string) error
	DeleteMemberByAccountID(ctx context.Context, accountID string) error
	MergeMembersByAccountID(ctx context.Context, absorbedUID, targetUID string) error
	CreateMemberWithAccountID(ctx context.Context, tenantID, name string, phone, accountID *string, role string) (*MemberRecord, error)
	UpdateTenantPlanByAccountID(ctx context.Context, accountID, plan string, expiresAt *time.Time) error
}
