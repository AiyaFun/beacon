package store

import (
	"context"
	"time"
)

// ApiTokenRow 与 TS listApiTokens 返回形状一致：只回 prefix（前12位+…），不回明文。
type ApiTokenRow struct {
	ID         string     `json:"id"`
	Label      string     `json:"label"`
	Prefix     string     `json:"prefix"`
	CreatedAt  time.Time  `json:"createdAt"`
	LastUsedAt *time.Time `json:"lastUsedAt"`
}

// ApiTokenRecord 是内存 store 的完整记录（含明文，仅进程内）。
type ApiTokenRecord struct {
	ID         string
	Token      string
	MemberID   string
	Label      string
	CreatedAt  time.Time
	LastUsedAt *time.Time
	RevokedAt  *time.Time
}

type ApiTokenStore interface {
	ListApiTokens(ctx context.Context, memberID string) ([]ApiTokenRow, error)
	// IssueApiToken 存明文 token（与 TS prisma.apiToken.create 一致），返回行 id。
	IssueApiToken(ctx context.Context, memberID, label, token string) (string, error)
	// RevokeApiToken 带 memberId 限定，返回是否确有未吊销行被吊销。
	RevokeApiToken(ctx context.Context, memberID, id string) (bool, error)
}

const DemoTenantID = "demo-tenant-fixed-0001"

const DemoWorkspaceID = "demo-workspace-fixed-0001"
