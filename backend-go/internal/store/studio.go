package store

import (
	"context"
	"time"
)

// ── studio 域数据层（草稿/版本/封面素材/风格预设/发布登记）──

type DraftRec struct {
	ID, AccountID, Title, Platform, Status string
	TopicID, ParentDraftID, CoverAssetID   *string
}

type VersionRec struct {
	Seq        int
	AuthorType string
	Content    string
	Diff       *string
}

type RegRecord struct {
	ID, AccountID, Platform string
	DraftID, TopicID        *string
	Title, ContentText      string
	PlatformItemID          *string
	NeedsBackfill           bool
	FromRecommend           bool
}

type StylePresetRec struct {
	ID, WorkspaceID, Name, Description string
}

type MediaRec struct {
	ID, WorkspaceID, Kind, Mime, Meta string
	AccountID, DraftID, Label         *string
	Size                              int
	Pinned                            bool
	CreatedAt                         time.Time
}

type MediaCreateRec struct {
	WorkspaceID, Kind, Mime string
	AccountID, DraftID, Label *string
	Meta                    string
	Data                    []byte
	Encrypted               bool
	Size                    int
	Consented               bool
	ConsentVersion          string
}

type RedlineWord struct {
	Word       string
	Suggestion *string
}

type StudioStore interface {
	DraftByAccount(ctx context.Context, accountID, id string) (*DraftRec, error)
	DraftByWorkspace(ctx context.Context, workspaceID, id string) (*DraftRec, error)
	DraftCreate(ctx context.Context, rec DraftRec) (string, error)
	DraftTouch(ctx context.Context, id string) error
	DraftSetStatus(ctx context.Context, id, status string) error
	DraftSetTitle(ctx context.Context, id, title string) error
	DraftSetCover(ctx context.Context, id string, assetID *string) error
	DraftClearCoverByAsset(ctx context.Context, assetID string) error
	DraftDelete(ctx context.Context, id string) error
	AccountPersonaPlatforms(ctx context.Context, accountID string) ([]string, bool, error)

	LastVersion(ctx context.Context, draftID string) (seq int, content string, found bool, err error)
	VersionGet(ctx context.Context, draftID string, seq int) (*VersionRec, error)
	VersionCreate(ctx context.Context, draftID string, seq int, author, content, diff string) error

	TopicInfo(ctx context.Context, topicID string) (angle, sourceType string, err error)
	WorkItemBlocking(ctx context.Context, workspaceID, draftID string) (int, error)
	PublishDetachDraft(ctx context.Context, accountID, draftID string) error
	SetTopicStateByID(ctx context.Context, topicID, state string) error

	RegPrior(ctx context.Context, accountID, draftID, platform string) (*RegRecord, error)
	RegOwner(ctx context.Context, accountID, itemID string) (*RegRecord, error)
	RegCreate(ctx context.Context, rec RegRecord) (string, error)
	RegUpdate(ctx context.Context, id string, rec RegRecord) error
	RegDelete(ctx context.Context, id string) error

	StyleList(ctx context.Context, ws string) ([]StylePresetRec, error)
	StyleCount(ctx context.Context, ws string) (int, error)
	StyleCreate(ctx context.Context, rec StylePresetRec) (string, error)
	StyleDelete(ctx context.Context, ws, id string) (bool, error)

	MediaListLibrary(ctx context.Context, ws, accountID string) ([]MediaRec, error)
	MediaListDraftCovers(ctx context.Context, ws, draftID string) ([]MediaRec, error)
	MediaCountLibrary(ctx context.Context, ws string) (int, error)
	MediaCreate(ctx context.Context, rec MediaCreateRec) (string, error)
	MediaDelete(ctx context.Context, ws, id string) (bool, error)
	MediaOwnedCover(ctx context.Context, ws, id string) (bool, error)
	MediaPin(ctx context.Context, ws, id string, pinned bool) (bool, error)

	RedlineWords(ctx context.Context) ([]RedlineWord, error)
}
