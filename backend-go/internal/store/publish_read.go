package store

// publish 域读面（轮9）：对位 TS publish/page.tsx + lib/publish/plan.ts listPlans。
// 计划/任务全字段（看板+逐条推进共用），凭证只回 status/lastError，绝不回密钥。

import (
	"context"
	"fmt"
	"sort"
	"time"
)

type PublishTaskFull struct {
	ID, Platform, Channel, Status, Title, Content, Extra string
	Error, PublishedURL                                  *string
	ExternalRef                                          *string
}

type PublishPlanFull struct {
	ID, DraftID, DraftTitle, Status string
	CreatedAt                       time.Time
	Tasks                           []PublishTaskFull
}

type PublishReadStore interface {
	PublishPlansFull(ctx context.Context, workspaceID, accountID, status, includeID string, take int) ([]PublishPlanFull, error)
	WechatCredStatus(ctx context.Context, accountID string) (status, lastError string, found bool, err error)
}

func (p *Postgres) PublishPlansFull(ctx context.Context, workspaceID, accountID, status, includeID string, take int) ([]PublishPlanFull, error) {
	q := `SELECT pl.id,pl."draftId",COALESCE(d.title,''),pl.status,pl."createdAt" FROM "PublishPlan" pl LEFT JOIN "Draft" d ON d.id=pl."draftId" WHERE pl."workspaceId"=$1 AND pl."accountId"=$2`
	args := []any{workspaceID, accountID}
	if includeID != "" {
		q += ` AND (pl.id=$3 OR pl.status=$4)`
		args = append(args, includeID, status)
	} else if status != "" {
		q += ` AND pl.status=$3`
		args = append(args, status)
	}
	q += ` ORDER BY pl."createdAt" DESC LIMIT $` + fmt.Sprintf("%d", len(args)+1)
	args = append(args, take)
	rows, err := p.Pool.Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var plans []PublishPlanFull
	for rows.Next() {
		var pl PublishPlanFull
		var draftTitle string
		if err := rows.Scan(&pl.ID, &pl.DraftID, &draftTitle, &pl.Status, &pl.CreatedAt); err != nil {
			return nil, err
		}
		if draftTitle == "" {
			draftTitle = "（草稿已删除）"
		}
		pl.DraftTitle = draftTitle
		plans = append(plans, pl)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range plans {
		trows, err := p.Pool.Query(ctx, `SELECT id,platform,channel,status,title,content,extra,error,"publishedUrl" FROM "PublishTask" WHERE "planId"=$1 ORDER BY "createdAt" ASC`, plans[i].ID)
		if err != nil {
			return nil, err
		}
		for trows.Next() {
			var t PublishTaskFull
			if err := trows.Scan(&t.ID, &t.Platform, &t.Channel, &t.Status, &t.Title, &t.Content, &t.Extra, &t.Error, &t.PublishedURL); err != nil {
				trows.Close()
				return nil, err
			}
			plans[i].Tasks = append(plans[i].Tasks, t)
		}
		trows.Close()
		if plans[i].Tasks == nil {
			plans[i].Tasks = []PublishTaskFull{}
		}
	}
	if plans == nil {
		plans = []PublishPlanFull{}
	}
	return plans, nil
}

func (p *Postgres) WechatCredStatus(ctx context.Context, accountID string) (string, string, bool, error) {
	var status string
	var lastErr *string
	err := p.Pool.QueryRow(ctx, `SELECT COALESCE(status,'untested'),"lastError" FROM "PublishCredential" WHERE "accountId"=$1 AND platform='wechat'`, accountID).Scan(&status, &lastErr)
	if err != nil {
		return "", "", false, nil
	}
	le := ""
	if lastErr != nil {
		le = *lastErr
	}
	return status, le, true, nil
}

// ── Memory ──

func (m *Memory) PublishPlansFull(_ context.Context, workspaceID, accountID, status, includeID string, take int) ([]PublishPlanFull, error) {
	// Memory 种子 PublishPlans 不带 workspace/account 维度（测试种子按单租户写入），仅按状态/置顶过滤。
	var out []PublishPlanFull
	for _, pl := range m.PublishPlans {
		if includeID != "" && pl.ID == includeID {
			out = append(out, pl)
			continue
		}
		if status == "" || pl.Status == status {
			out = append(out, pl)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if includeID != "" {
			if out[i].ID == includeID {
				return true
			}
			if out[j].ID == includeID {
				return false
			}
		}
		return out[i].CreatedAt.After(out[j].CreatedAt)
	})
	// 置顶条之外再按 take 截断（与 TS include 语义近似：名单规模由状态集决定）
	if includeID == "" && len(out) > take {
		out = out[:take]
	}
	if out == nil {
		out = []PublishPlanFull{}
	}
	return out, nil
}

func (m *Memory) WechatCredStatus(_ context.Context, accountID string) (string, string, bool, error) {
	if m.WXCStatus == nil {
		return "", "", false, nil
	}
	s, ok := m.WXCStatus[accountID]
	if !ok {
		return "", "", false, nil
	}
	return s.Status, s.LastError, true, nil
}
