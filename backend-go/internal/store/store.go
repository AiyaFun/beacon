package store

import (
	"context"
	"time"
)

type Workspace struct {
	ID       string `json:"id"`
	TenantID string `json:"tenantId"`
	Name     string `json:"name"`
	// 网页 extension 域配置（agentToolConfig JSON / browserReadEnabled），仅内部用。
	AgentToolConfig    string `json:"-"`
	BrowserReadEnabled bool   `json:"-"`
}
type IngestAuth struct {
	Workspace Workspace
	TokenID   *string
	Legacy    bool
}
type APIPrincipal struct {
	TokenID     string
	MemberID    string
	MemberName  string
	Role        string
	Status      string
	TenantID    string
	WorkspaceID string
	AccountID   string
}
type Competitor struct {
	ID            string     `json:"id"`
	Platform      string     `json:"platform"`
	Handle        string     `json:"handle"`
	Name          string     `json:"name"`
	LastCrawledAt *time.Time `json:"lastCrawledAt"`
	Collectable   bool       `json:"collectable"`
	ViaRecipe     bool       `json:"viaRecipe"`
	URL           *string    `json:"url"`
}
type Account struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Platform string `json:"platform"`
	Handle   string `json:"handle"`
	Status   string `json:"status"`
}
type Run struct {
	ID        string    `json:"runId"`
	Goal      string    `json:"goal"`
	Status    string    `json:"status"`
	Answer    *string   `json:"answer"`
	Error     *string   `json:"error"`
	CreatedAt time.Time `json:"createdAt"`
}
type BrowserTask struct {
	ID        string  `json:"id"`
	Kind      string  `json:"kind"`
	Status    string  `json:"status"`
	Origin    string  `json:"origin"`
	Result    *string `json:"result"`
	ClaimedBy string  `json:"-"`
	// WorkspaceID/Payload 仅内存防双跑比对用，不外发。
	WorkspaceID string    `json:"-"`
	Payload     string    `json:"-"`
	Attempts    int       `json:"-"`
	Error       *string   `json:"error"`
	CreatedAt   time.Time `json:"createdAt"`
	UpdatedAt   time.Time `json:"updatedAt"`
	ExpiresAt   time.Time `json:"expiresAt"`
}
type PublishTask struct {
	ID       string `json:"id"`
	Platform string `json:"platform"`
	Status   string `json:"status"`
	Title    string `json:"title"`
	Content  string `json:"content"`
	Extra    string `json:"-"`
}

type Store interface {
	Ping(ctx context.Context) error
	ResolveIngestByHashOrPlain(ctx context.Context, hash, plain string) (*IngestAuth, error)
	ResolveAPIToken(ctx context.Context, plain string) (*APIPrincipal, error)
	ListCompetitors(ctx context.Context, workspaceID string) ([]Competitor, error)
	ListAccounts(ctx context.Context, workspaceID string) ([]Account, error)
	ListRuns(ctx context.Context, workspaceID string, limit int) ([]Run, error)
	GetRun(ctx context.Context, workspaceID, id string) (*Run, error)
	CancelRun(ctx context.Context, workspaceID, id string) (*Run, error)
	GetBrowserTask(ctx context.Context, workspaceID, id string) (*BrowserTask, error)
	ClaimPublishTasks(ctx context.Context, workspaceID, claimer, platform string, limit int) ([]PublishTask, error)
	PeekPublishTasks(ctx context.Context, workspaceID, platform string, limit int) ([]PublishTask, error)
	ApplyPublishReceipt(ctx context.Context, workspaceID, taskID, status string, url, errText *string) error
	ClaimBrowserTask(ctx context.Context, workspaceID, claimer string, kinds []string) (*BrowserTask, error)
}
