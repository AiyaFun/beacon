package store

import "context"

// ── skills 域数据层（技能中心 / AI 自写工具 / 程序技能 / 采集配方删除）──

type ContentSkillRec struct {
	ID, Slug, Name, Description, Emoji, Platform, Category, PromptTemplate, OutputKind, Version string
	TenantID, SourceAuthor                                                                      *string
	IsBuiltin, Enabled                                                                          bool
}

type SkillsStore interface {
	GetSkill(ctx context.Context, id string) (*ContentSkillRec, error)
	// SkillInstalled 查安装且启用（runSkill 的前置闸）。
	SkillInstalled(ctx context.Context, tenantID, skillID string) (bool, error)
	// ExportSkill 取可导出技能：本租户的或内置的（与 TS exportSkillPack 谓词一致）。
	ExportSkill(ctx context.Context, tenantID, id string) (*ContentSkillRec, error)
	InstallSkill(ctx context.Context, tenantID, skillID string) error
	UninstallSkill(ctx context.Context, tenantID, skillID string) error
	CreateSkill(ctx context.Context, rec ContentSkillRec) (string, error)
	DeleteProcedure(ctx context.Context, workspaceID, id string) (bool, error)
	DeleteRecipe(ctx context.Context, workspaceID, id string) (bool, error)
	GetAiToolStatus(ctx context.Context, workspaceID, id string) (status string, found bool, err error)
	SetAiToolStatus(ctx context.Context, workspaceID, id, status string) (bool, error)
	DeleteAiTool(ctx context.Context, workspaceID, id string) (bool, error)
}

type ProcedureRec struct {
	ID, WorkspaceID string
}

type AiToolRec struct {
	ID, WorkspaceID, Status string
}
