package store

import (
	"context"
	"encoding/json"
	"time"
)

// publish 写面（轮12）：建计划取稿（原稿+派生稿最新版）与直发状态机落库。
// 直发防双发：claim = 以 externalRef 占位抢占（仅 ready/filled 且未被占者得），
// 成功覆写为平台凭据，失败落 failed——状态词表不变（不造 submitting 这类野状态）。

type PlanDraft struct {
	ID, Title, Platform string
	CoverAssetID        *string
	Content             string
	Children            []PlanDraft
}

type PlanTaskSeed struct {
	Platform, Channel, Title, Content string
	UsedBaseDraft                     bool
	CoverAssetID                      *string
	Tags                              []string
	Topics                            []string
	FirstComment                      string
	Style                             string
	CoverURL                          string
	CoverRatio                        string
	CoverFormat                       string
}

func buildPlanTaskExtra(t PlanTaskSeed) string {
	m := map[string]any{"usedBaseDraft": t.UsedBaseDraft}
	if len(t.Tags) > 0 {
		m["tags"] = t.Tags
	}
	if len(t.Topics) > 0 {
		m["topics"] = t.Topics
	}
	if t.FirstComment != "" {
		m["firstComment"] = t.FirstComment
	}
	if t.Style != "" {
		m["style"] = t.Style
	}
	if t.CoverURL != "" {
		m["coverUrl"] = t.CoverURL
	}
	if t.CoverRatio != "" {
		m["coverRatio"] = t.CoverRatio
	}
	if t.CoverFormat != "" {
		m["coverFormat"] = t.CoverFormat
	}
	b, _ := json.Marshal(m)
	return string(b)
}

type RunTask struct {
	ID, PlanID, Platform, Channel, Status, Title, Content, Extra string
	CoverAssetID                                                 *string
	AccountID, WorkspaceID                                       string
}

type PublishWriteStore interface {
	DraftForPlan(ctx context.Context, accountID, draftID string) (*PlanDraft, error)
	PlanCreateFull(ctx context.Context, workspaceID, accountID, memberID, draftID string, tasks []PlanTaskSeed) (string, error)
	PlanTaskForRun(ctx context.Context, workspaceID, taskID string) (*RunTask, error)
	PlanTaskClaim(ctx context.Context, taskID, token string) (bool, error)
	PlanTaskSetSubmitted(ctx context.Context, taskID, mediaID string, submitToPublish bool, extra string) error
	PlanTaskSetFailed(ctx context.Context, taskID, errText string) error
}

func (p *Postgres) DraftForPlan(ctx context.Context, accountID, draftID string) (*PlanDraft, error) {
	var d PlanDraft
	err := p.Pool.QueryRow(ctx, `SELECT d.id,d.title,d.platform,d."coverAssetId",COALESCE((SELECT v.content FROM "DraftVersion" v WHERE v."draftId"=d.id ORDER BY v.seq DESC LIMIT 1),'') FROM "Draft" d WHERE d.id=$1 AND d."accountId"=$2`, draftID, accountID).Scan(&d.ID, &d.Title, &d.Platform, &d.CoverAssetID, &d.Content)
	if err != nil {
		return nil, nil
	}
	rows, err := p.Pool.Query(ctx, `SELECT d.id,d.title,d.platform,d."coverAssetId",COALESCE((SELECT v.content FROM "DraftVersion" v WHERE v."draftId"=d.id ORDER BY v.seq DESC LIMIT 1),'') FROM "Draft" d WHERE d."parentDraftId"=$1 AND d."accountId"=$2`, draftID, accountID)
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var c PlanDraft
			if err := rows.Scan(&c.ID, &c.Title, &c.Platform, &c.CoverAssetID, &c.Content); err == nil {
				d.Children = append(d.Children, c)
			}
		}
	}
	return &d, nil
}

func (p *Postgres) PlanCreateFull(ctx context.Context, workspaceID, accountID, memberID, draftID string, tasks []PlanTaskSeed) (string, error) {
	tx, err := p.Pool.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer tx.Rollback(ctx)
	id := newCUIDish()
	if _, err := tx.Exec(ctx, `INSERT INTO "PublishPlan" (id,"workspaceId","accountId","draftId",status,"aigcConfirmed","createdBy") VALUES ($1,$2,$3,$4,'open',true,$5)`, id, workspaceID, accountID, draftID, memberID); err != nil {
		return "", err
	}
	for _, t := range tasks {
		extra := buildPlanTaskExtra(t)
		if _, err := tx.Exec(ctx, `INSERT INTO "PublishTask" (id,"planId",platform,channel,status,title,content,extra,"coverAssetId") VALUES ($1,$2,$3,$4,'ready',$5,$6,$7,$8)`, newCUIDish(), id, t.Platform, t.Channel, t.Title, t.Content, extra, t.CoverAssetID); err != nil {
			return "", err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return "", err
	}
	return id, nil
}

func (p *Postgres) PlanTaskForRun(ctx context.Context, workspaceID, taskID string) (*RunTask, error) {
	var t RunTask
	err := p.Pool.QueryRow(ctx, `SELECT t.id,t."planId",t.platform,t.channel,t.status,t.title,t.content,COALESCE(t.extra,'{}'),t."coverAssetId",pl."accountId",pl."workspaceId" FROM "PublishTask" t JOIN "PublishPlan" pl ON pl.id=t."planId" WHERE t.id=$1 AND pl."workspaceId"=$2`, taskID, workspaceID).Scan(&t.ID, &t.PlanID, &t.Platform, &t.Channel, &t.Status, &t.Title, &t.Content, &t.Extra, &t.CoverAssetID, &t.AccountID, &t.WorkspaceID)
	if err != nil {
		return nil, nil
	}
	return &t, nil
}

func (p *Postgres) PlanTaskClaim(ctx context.Context, taskID, token string) (bool, error) {
	tag, err := p.Pool.Exec(ctx, `UPDATE "PublishTask" SET "externalRef"=$1 WHERE id=$2 AND status IN ('ready','filled') AND "externalRef" IS NULL`, token, taskID)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, nil
}

func (p *Postgres) PlanTaskSetSubmitted(ctx context.Context, taskID, mediaID string, submitToPublish bool, extra string) error {
	_, err := p.Pool.Exec(ctx, `UPDATE "PublishTask" SET status='submitted', "externalRef"=$1, error=NULL, extra=$2 WHERE id=$3`, mediaID, extra, taskID)
	return err
}

func (p *Postgres) PlanTaskSetFailed(ctx context.Context, taskID, errText string) error {
	if len([]rune(errText)) > 300 {
		errText = string([]rune(errText)[:300])
	}
	_, err := p.Pool.Exec(ctx, `UPDATE "PublishTask" SET status='failed', error=$1 WHERE id=$2`, errText, taskID)
	return err
}

func (m *Memory) DraftForPlan(_ context.Context, accountID, draftID string) (*PlanDraft, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var base *DraftRec
	for i := range m.Drafts {
		if m.Drafts[i].ID == draftID && m.Drafts[i].AccountID == accountID {
			base = &m.Drafts[i]
		}
	}
	if base == nil {
		return nil, nil
	}
	content := ""
	if vs := m.Versions[base.ID]; len(vs) > 0 {
		content = vs[len(vs)-1].Content
	}
	out := &PlanDraft{ID: base.ID, Title: base.Title, Platform: base.Platform, Content: content}
	for i := range m.Drafts {
		c := m.Drafts[i]
		if c.ParentDraftID != nil && *c.ParentDraftID == draftID && c.AccountID == accountID {
			cc := ""
			if vs := m.Versions[c.ID]; len(vs) > 0 {
				cc = vs[len(vs)-1].Content
			}
			out.Children = append(out.Children, PlanDraft{ID: c.ID, Title: c.Title, Platform: c.Platform, Content: cc})
		}
	}
	return out, nil
}

func (m *Memory) PlanCreateFull(_ context.Context, workspaceID, accountID, memberID, draftID string, tasks []PlanTaskSeed) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	id := newCUIDish()
	title := ""
	for _, d := range m.Drafts {
		if d.ID == draftID {
			title = d.Title
		}
	}
	pl := PublishPlanFull{ID: id, DraftID: draftID, DraftTitle: title, Status: "open", CreatedAt: time.Now()}
	for _, t := range tasks {
		extra := buildPlanTaskExtra(t)
		pl.Tasks = append(pl.Tasks, PublishTaskFull{ID: newCUIDish(), Platform: t.Platform, Channel: t.Channel, Status: "ready", Title: t.Title, Content: t.Content, Extra: extra})
	}
	m.PublishPlans = append([]PublishPlanFull{pl}, m.PublishPlans...)
	return id, nil
}

func (m *Memory) planTaskIdx(taskID string) (int, int) {
	for i := range m.PublishPlans {
		for j := range m.PublishPlans[i].Tasks {
			if m.PublishPlans[i].Tasks[j].ID == taskID {
				return i, j
			}
		}
	}
	return -1, -1
}

func (m *Memory) PlanTaskForRun(_ context.Context, workspaceID, taskID string) (*RunTask, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	i, j := m.planTaskIdx(taskID)
	if i < 0 {
		return nil, nil
	}
	t := m.PublishPlans[i].Tasks[j]
	return &RunTask{ID: t.ID, PlanID: m.PublishPlans[i].ID, Platform: t.Platform, Channel: t.Channel, Status: t.Status, Title: t.Title, Content: t.Content, Extra: t.Extra, WorkspaceID: workspaceID}, nil
}

func (m *Memory) PlanTaskClaim(_ context.Context, taskID, token string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	i, j := m.planTaskIdx(taskID)
	if i < 0 {
		return false, nil
	}
	t := &m.PublishPlans[i].Tasks[j]
	if (t.Status == "ready" || t.Status == "filled") && (t.ExternalRef == nil || *t.ExternalRef == "") {
		t.ExternalRef = &token
		return true, nil
	}
	return false, nil
}

func (m *Memory) PlanTaskSetSubmitted(_ context.Context, taskID, mediaID string, submitToPublish bool, extra string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	i, j := m.planTaskIdx(taskID)
	if i < 0 {
		return nil
	}
	t := &m.PublishPlans[i].Tasks[j]
	t.Status = "submitted"
	t.ExternalRef = &mediaID
	t.Error = nil
	t.Extra = extra
	return nil
}

func (m *Memory) PlanTaskSetFailed(_ context.Context, taskID, errText string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	i, j := m.planTaskIdx(taskID)
	if i < 0 {
		return nil
	}
	if len([]rune(errText)) > 300 {
		errText = string([]rune(errText)[:300])
	}
	t := &m.PublishPlans[i].Tasks[j]
	t.Status = "failed"
	t.Error = &errText
	return nil
}
