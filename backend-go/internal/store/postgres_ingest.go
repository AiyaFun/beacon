package store

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

func newCUIDish() string {
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	return "c" + hex.EncodeToString(b)
}

func (p *Postgres) IngestCompetitor(ctx context.Context, ws string, pl IngestPayload) (*IngestResult, error) {
	auto := pl.AutoSubscribe != nil && *pl.AutoSubscribe
	// 注：TS 还有 DataRemovalRequest 停采闸 + automationConfig 工作区开关 + followers 健康闸，Go 版未迁（见 docs），切流前必须补。
	tx, err := p.Pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	var compID, compName string
	var followers int
	err = tx.QueryRow(ctx, `SELECT id,name,followers FROM "CompetitorAccount" WHERE platform=$1 AND handle=$2`, pl.Platform, pl.Handle).Scan(&compID, &compName, &followers)
	newly := false
	if err != nil {
		if !auto {
			return &IngestResult{OK: false, Error: "该竞对不在库中——请先在竞对监控页添加，或开启插件的自动建档", Code: "not_found"}, nil
		}
		compID = newCUIDish()
		compName = pl.Handle
		if pl.Profile != nil && pl.Profile.Name != nil {
			compName = *pl.Profile.Name
		}
		var f int64
		if pl.Profile != nil && pl.Profile.Followers != nil {
			f = *pl.Profile.Followers
		}
		var av, bio *string
		if pl.Profile != nil {
			av = pl.Profile.Avatar
			bio = pl.Profile.Bio
		}
		if _, err := tx.Exec(ctx, `INSERT INTO "CompetitorAccount"(id,platform,handle,name,followers,avatar,bio,"lastCrawledAt") VALUES($1,$2,$3,$4,$5,$6,$7,now())`, compID, pl.Platform, pl.Handle, compName, f, av, bio); err != nil {
			return nil, err
		}
	}
	var watchID string
	err = tx.QueryRow(ctx, `SELECT id FROM "WatchlistItem" WHERE "workspaceId"=$1 AND "competitorId"=$2`, ws, compID).Scan(&watchID)
	if err != nil {
		if !auto {
			return &IngestResult{OK: false, Error: "本工作区未订阅该竞对——请先在竞对监控页订阅，或开启插件的自动订阅", Code: "not_subscribed"}, nil
		}
		if _, err := tx.Exec(ctx, `INSERT INTO "WatchlistItem"(id,"workspaceId","competitorId") VALUES($1,$2,$3)`, newCUIDish(), ws, compID); err != nil {
			return nil, err
		}
		newly = true
	}
	profileUpdated := false
	if pl.Profile != nil {
		sets := []string{`"lastCrawledAt"=now()`}
		args := []any{}
		n := 1
		add := func(col string, v any) {
			sets = append(sets, fmt.Sprintf("%s=$%d", col, n))
			args = append(args, v)
			n++
		}
		if pl.Profile.Name != nil {
			add("name", *pl.Profile.Name)
		}
		if pl.Profile.Followers != nil {
			add("followers", *pl.Profile.Followers)
		}
		if pl.Profile.Avatar != nil {
			add("avatar", *pl.Profile.Avatar)
		}
		if pl.Profile.Bio != nil {
			add("bio", *pl.Profile.Bio)
		}
		args = append(args, compID)
		if _, err := tx.Exec(ctx, `UPDATE "CompetitorAccount" SET `+strings.Join(sets, ",")+fmt.Sprintf(` WHERE id=$%d`, n), args...); err != nil {
			return nil, err
		}
		profileUpdated = len(args) > 1
	}
	posts := 0
	withMetrics := 0
	for _, post := range pl.Posts {
		metricsJSON := "{}"
		if len(post.Metrics) > 0 {
			b, _ := json.Marshal(post.Metrics)
			metricsJSON = string(b)
			withMetrics++
		}
		views := post.Metrics["views"]
		hot := float64(views) / 20000.0
		var postID string
		err := tx.QueryRow(ctx, `INSERT INTO "CrawledPost"(id,"competitorId",platform,"platformItemId",title,summary,url,"publishedAt",metrics,"hotScore") VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10) ON CONFLICT (platform,"platformItemId") DO UPDATE SET metrics=(("CrawledPost".metrics)::jsonb || EXCLUDED.metrics::jsonb)::text RETURNING id`, newCUIDish(), compID, pl.Platform, post.PlatformItemID, func() string {
			if post.Title == "" {
				return "(无标题)"
			}
			return post.Title
		}(), post.Summary, post.URL, post.PublishedAt, metricsJSON, hot).Scan(&postID)
		if err != nil {
			return nil, err
		}
		if len(post.Metrics) > 0 {
			src := "home"
			if pl.Source != nil {
				src = *pl.Source
			}
			if _, err := tx.Exec(ctx, `INSERT INTO "PostMetricSnapshot"(id,"postId",metrics,source) VALUES($1,$2,$3,$4)`, newCUIDish(), postID, metricsJSON, src); err != nil {
				return nil, err
			}
		}
		_ = views
		posts++
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	r := &IngestResult{OK: true, Competitor: compID, Posts: posts, WithMetrics: withMetrics, ProfileUpdated: profileUpdated}
	if newly {
		b := true
		r.NewlySubscribed = &b
	}
	return r, nil
}
func (p *Postgres) CompleteBrowserTask(ctx context.Context, ws, taskID, claimer string, o CompleteOutcome) (*CompleteResult, error) {
	var status, claimedBy, kind string
	var attempts int
	err := p.Pool.QueryRow(ctx, `SELECT status,COALESCE("claimedBy",''),kind,attempts FROM "BrowserTask" WHERE id=$1 AND "workspaceId"=$2`, taskID, ws).Scan(&status, &claimedBy, &kind, &attempts)
	if err != nil {
		return &CompleteResult{OK: false, Error: "任务不存在"}, nil
	}
	if status != "claimed" {
		return &CompleteResult{OK: false, Error: fmt.Sprintf("任务当前状态是 %s，不能交付（结果未入库）", status)}, nil
	}
	if claimedBy != "" && claimer != "" && claimedBy != claimer {
		return &CompleteResult{OK: false, Error: "这条活已被另一台执行器重新领走，这份迟到的结果不收（未入库）"}, nil
	}
	if o.OK {
		res := ""
		if o.Result != nil {
			res = *o.Result
			if len(res) > 500 {
				res = res[:500]
			}
		}
		// data/parsed 原料先落 resultData（TS 会再分发落库，Go 版二期补 ingestParsed 分发）
		var rd *string
		if o.Data != nil || o.Parsed != nil {
			b, _ := json.Marshal(map[string]any{"data": o.Data, "parsed": o.Parsed})
			s := string(b)
			rd = &s
		}
		tag, err := p.Pool.Exec(ctx, `UPDATE "BrowserTask" SET status='done',result=$3,error=NULL,"leaseUntil"=NULL,"resultData"=COALESCE($4,"resultData"),"updatedAt"=now() WHERE id=$1 AND "workspaceId"=$2 AND status='claimed'`, taskID, ws, res, rd)
		if err != nil {
			return nil, err
		}
		if tag.RowsAffected() == 0 {
			return &CompleteResult{OK: false, Error: "这条活刚被取代或取消了，这次结果不收"}, nil
		}
		return &CompleteResult{OK: true, Status: "done"}, nil
	}
	errText := "未说明原因"
	if o.Error != nil {
		errText = *o.Error
		if len(errText) > 300 {
			errText = errText[:300]
		}
	}
	unknown := strings.Contains(errText, "不认识")
	retriable := map[string]bool{"collect_competitor": true, "collect_self_profile": true, "open_and_read": true, "collect_self_backend": true, "collect_competitor_recipe": true, "collect_self_recipe": true}[kind]
	newStatus := "failed"
	if !unknown && retriable && attempts < 3 {
		newStatus = "pending"
	}
	tag, err := p.Pool.Exec(ctx, `UPDATE "BrowserTask" SET status=$3,error=$4,"claimedBy"=NULL,"claimedAt"=NULL,"leaseUntil"=NULL,"updatedAt"=now() WHERE id=$1 AND "workspaceId"=$2 AND status='claimed'`, taskID, ws, newStatus, errText)
	if err != nil {
		return nil, err
	}
	if tag.RowsAffected() == 0 {
		return &CompleteResult{OK: false, Error: "这条活刚被取代或取消了，这次结果不收"}, nil
	}
	return &CompleteResult{OK: true, Status: newStatus}, nil
}
func (p *Postgres) GetBrowserTaskRaw(ctx context.Context, ws, taskID string) (*BrowserTask, error) {
	return p.GetBrowserTask(ctx, ws, taskID)
}
func (p *Postgres) CreateAccount(ctx context.Context, ws, name, platform string, handle *string) (*Account, bool, error) {
	var cnt int
	_ = p.Pool.QueryRow(ctx, `SELECT count(*) FROM "CreatorAccount" WHERE "workspaceId"=$1`, ws).Scan(&cnt)
	if cnt >= 30 {
		return nil, false, fmt.Errorf("账号数量已达上限")
	}
	if handle != nil {
		var a Account
		err := p.Pool.QueryRow(ctx, `SELECT id,name,platform,COALESCE(handle,''),status FROM "CreatorAccount" WHERE "workspaceId"=$1 AND platform=$2 AND handle=$3`, ws, platform, *handle).Scan(&a.ID, &a.Name, &a.Platform, &a.Handle, &a.Status)
		if err == nil {
			return &a, false, nil
		}
	}
	a := Account{ID: newCUIDish(), Name: name, Platform: platform, Status: "active"}
	if handle != nil {
		a.Handle = *handle
	}
	_, err := p.Pool.Exec(ctx, `INSERT INTO "CreatorAccount"(id,"workspaceId",name,platform,handle) VALUES($1,$2,$3,$4,$5)`, a.ID, ws, name, platform, handle)
	if err != nil {
		return nil, false, err
	}
	return &a, true, nil
}

var _ = time.Now
