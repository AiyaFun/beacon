package store

import (
	"context"
	"time"
)

// ── extension/desktop 域（ingest self/inspiration/parser/recipe/executor 的数据层）──

type OwnPost struct {
	PlatformItemID string
	Title          *string
	PublishedAt    *time.Time
	Metrics        map[string]any // 已由 API 层按 TS metricsSchema 清洗（计数取整、completion/sources 归一）
}

type OwnPostResult struct {
	Updated, Created, Skipped, Moved int
	TargetID, TargetName             string
}

type DailyStat struct {
	Date          string
	Followers     *int
	FollowerDelta *int
	Views         *int
	Interactions  *int
}

type AudienceBuckets struct {
	Gender, Age, Region, Interest map[string]float64
}

type Inspiration struct {
	ID, WorkspaceID string
	AccountID       *string
	Title           string
	Note            *string
	URL             *string
	Platform        *string
	Author          *string
	Source          string
	Tags            []string
	State           string
	AskedBreak      string
	AskedCount      int
	AskedWorks      int
	CreatedAt       time.Time
}

type ParserRule struct {
	Platform  string   `json:"platform"`
	Field     string   `json:"field"`
	Selectors []string `json:"selectors"`
	Anchors   []string `json:"anchors"`
	Version   int      `json:"version"`
}

type ScrapeRecipeRow struct {
	ID, TenantID, WorkspaceID, Name, Origin string
	PathPattern                             *string
	RulesJSON, OptionsJSON                  string
	Status                                  string
	Version                                 int
	PlatformKey                             *string
	FailCount                               int
}

type ExtensionStore interface {
	// self
	WorkspaceAccounts(ctx context.Context, ws string) ([]Account, error)
	IngestOwnPosts(ctx context.Context, ws, platform, targetAccountID string, posts []OwnPost, channel string) (*OwnPostResult, error)
	PrevFollowers(ctx context.Context, accountID, platform string) (*int, error)
	IngestOwnAccount(ctx context.Context, accountID, platform string, stats []DailyStat, aud *AudienceBuckets, followersRejected bool, healthNote *string) (statCount int, audienceWritten bool, err error)
	ResolveDefaultAccount(ctx context.Context, ws string, bound *string) (string, error)
	// inspiration
	IngestInspiration(ctx context.Context, ws string, in Inspiration) (id string, duplicate bool, total int, err error)
	// parser
	ActiveParserRules(ctx context.Context) (rules []ParserRule, version string, err error)
	RecordParserIncident(ctx context.Context, ws, platform, scope, field, skeleton, screenshot, note string) (id string, created bool, err error)
	// recipe
	EnsurePlatformRecipes(ctx context.Context, tenantID, ws string) error
	ListScrapeRecipes(ctx context.Context, ws string) ([]ScrapeRecipeRow, error)
	GetScrapeRecipe(ctx context.Context, ws, id string) (*ScrapeRecipeRow, error)
	RecordScrapeResult(ctx context.Context, ws, id string, ok bool) (status string, shouldRelearn bool, err error)
	SaveScrapeRecord(ctx context.Context, tenantID, ws, recipeID, url string, values map[string]string, rows []map[string]string, want int) (saved bool, got, rowCount int, err error)
	SiteRemovalRequested(ctx context.Context, origin string) (bool, error)
	PlatformRecipeFor(ctx context.Context, tenantID, ws, platform string) (*ScrapeRecipeRow, error)
}

// PlatformRecipeSeeds 与 TS PLATFORM_RECIPE_SEEDS 一致（字段顺序 f1..f8 是 platform-map 的位置契约，不可改序）。
var PlatformRecipeSeeds = map[string]struct {
	Name, Origin string
	Path         *string
}{
	"weibo":     {"微博主页（内置）", "https://weibo.com", nil},
	"kuaishou":  {"快手主页（内置）", "https://www.kuaishou.com", strPtr2("/profile/*")},
	"zhihu":     {"知乎主页（内置）", "https://www.zhihu.com", strPtr2("/people/*")},
	"toutiao":   {"头条号主页（内置）", "https://www.toutiao.com", strPtr2("/c/user/token/*")},
	"baijiahao": {"百家号主页（内置）", "https://author.baidu.com", strPtr2("/home/*")},
}

func strPtr2(s string) *string { return &s }

// PlatformRecipeFieldsJSON 是播种时写入 fields 列的固定契约（与 TS PLATFORM_RECIPE_FIELDS 的 key/label 一致）。
const PlatformRecipeFieldsJSON = `[{"key":"f1","label":"粉丝数"},{"key":"f2","label":"账号昵称"},{"key":"f3","label":"作品标题"},{"key":"f4","label":"作品链接"},{"key":"f5","label":"播放或阅读数"},{"key":"f6","label":"点赞数"},{"key":"f7","label":"评论数"},{"key":"f8","label":"发布时间"}]`

var RecipePlatforms = []string{"weibo", "kuaishou", "zhihu", "toutiao", "baijiahao"}
