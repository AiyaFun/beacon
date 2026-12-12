package store

import (
	"context"
	"encoding/json"
	"regexp"
	"strings"
	"time"
)

func (p *Postgres) WorkspaceAccounts(ctx context.Context, ws string) ([]Account, error) {
	return p.ListAccounts(ctx, ws)
}

// IngestOwnPosts 与 TS ingestOwnPostData 的写库部分一致：命中合并 metrics+快照，未命中建档+快照，最后写 CollectionRun 台账。
// 未迁旁路（见 docs）：learnFromPerformance 学习与 evaluateAndAlert 预警未在 Go 触发，切流前须补或明确由 TS worker 兜底。
func (p *Postgres) IngestOwnPosts(ctx context.Context, ws, platform, target string, posts []OwnPost, channel string) (*OwnPostResult, error) {
	accounts, err := p.ListAccounts(ctx, ws)
	if err != nil {
		return nil, err
	}
	byID := map[string]Account{}
	for _, a := range accounts {
		byID[a.ID] = a
	}
	res := &OwnPostResult{TargetID: target}
	if t, ok := byID[target]; ok {
		res.TargetName = t.Name
	}
	ids := make([]string, 0, len(posts))
	for _, po := range posts {
		ids = append(ids, po.PlatformItemID)
	}
	type exRow struct {
		id, accountID, platform string
		title                   *string
		publishedAt             *time.Time
		metrics                 string
	}
	existing := map[string]*exRow{}
	if len(ids) > 0 {
		accIDs := make([]string, 0, len(accounts))
		for _, a := range accounts {
			accIDs = append(accIDs, a.ID)
		}
		rows, err := p.Pool.Query(ctx, `SELECT id,"accountId",platform,title,"publishedAt",metrics,"platformItemId" FROM "PublishRecord" WHERE "platformItemId" = ANY($1) AND "accountId" = ANY($2)`, ids, accIDs)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		for rows.Next() {
			var r exRow
			var item string
			if err := rows.Scan(&r.id, &r.accountID, &r.platform, &r.title, &r.publishedAt, &r.metrics, &item); err != nil {
				return nil, err
			}
			if _, dup := existing[item]; !dup {
				c := r
				existing[item] = &c
			}
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	noiseTitle := regexp.MustCompile(`已通知\s*\d+\s*人|通知范围|已开启通知|查看历史版本|^\s*(?:阅读|在看|点赞|分享|评论|留言|送达)\s*\d`)
	var dates []*time.Time
	for _, po := range posts {
		dates = append(dates, po.PublishedAt)
		if len(po.Metrics) == 0 {
			res.Skipped++
			continue
		}
		metricsJSON, _ := json.Marshal(po.Metrics)
		if ex, ok := existing[po.PlatformItemID]; ok {
			owner := ex.accountID
			if ex.platform == platform {
				if holder, ok2 := byID[ex.accountID]; ok2 && holder.Platform != platform {
					if tgt, ok3 := byID[target]; ok3 && tgt.Platform == platform {
						if _, err := p.Pool.Exec(ctx, `UPDATE "PublishRecord" SET "accountId"=$2 WHERE id=$1`, ex.id, target); err != nil {
							return nil, err
						}
						owner = target
						res.Moved++
					}
				}
			}
			_ = owner
			var prev map[string]any
			_ = json.Unmarshal([]byte(ex.metrics), &prev)
			if prev == nil {
				prev = map[string]any{}
			}
			for k, v := range po.Metrics {
				prev[k] = v
			}
			merged, _ := json.Marshal(prev)
			fillTitle := false
			if po.Title != nil && strings.TrimSpace(*po.Title) != "" {
				et := ""
				if ex.title != nil {
					et = strings.TrimSpace(*ex.title)
				}
				if et == "" || noiseTitle.MatchString(et) {
					fillTitle = true
				}
			}
			fillDate := po.PublishedAt != nil && (ex.publishedAt == nil || po.PublishedAt.Before(*ex.publishedAt))
			switch {
			case fillTitle && fillDate:
				_, err = p.Pool.Exec(ctx, `UPDATE "PublishRecord" SET metrics=$2,title=$3,"publishedAt"=$4 WHERE id=$1`, ex.id, string(merged), *po.Title, *po.PublishedAt)
			case fillTitle:
				_, err = p.Pool.Exec(ctx, `UPDATE "PublishRecord" SET metrics=$2,title=$3 WHERE id=$1`, ex.id, string(merged), *po.Title)
			case fillDate:
				_, err = p.Pool.Exec(ctx, `UPDATE "PublishRecord" SET metrics=$2,"publishedAt"=$3 WHERE id=$1`, ex.id, string(merged), *po.PublishedAt)
			default:
				_, err = p.Pool.Exec(ctx, `UPDATE "PublishRecord" SET metrics=$2 WHERE id=$1`, ex.id, string(merged))
			}
			if err != nil {
				return nil, err
			}
			if _, err := p.Pool.Exec(ctx, `INSERT INTO "PerformanceSnapshot"(id,"publishId",metrics,source) VALUES($1,$2,$3,'plugin')`, newCUIDish(), ex.id, string(merged)); err != nil {
				return nil, err
			}
			res.Updated++
		} else {
			id := newCUIDish()
			if _, err := p.Pool.Exec(ctx, `INSERT INTO "PublishRecord"(id,"accountId",platform,"platformItemId",title,"needsBackfill","fromRecommend","publishedAt",metrics) VALUES($1,$2,$3,$4,$5,false,false,$6,$7)`, id, target, platform, po.PlatformItemID, po.Title, po.PublishedAt, string(metricsJSON)); err != nil {
				return nil, err
			}
			if _, err := p.Pool.Exec(ctx, `INSERT INTO "PerformanceSnapshot"(id,"publishId",metrics,source) VALUES($1,$2,$3,'plugin')`, newCUIDish(), id, string(metricsJSON)); err != nil {
				return nil, err
			}
			res.Created++
		}
	}
	note := (*string)(nil)
	if res.Skipped > 0 {
		s := itoa(res.Skipped) + " 条没有任何指标，已跳过"
		note = &s
	}
	_ = p.recordCollectionRun(ctx, ws, platform, target, res.TargetName, channel, dates, len(posts), res.Created, res.Updated, note)
	return res, nil
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	s := ""
	for n > 0 {
		s = string(rune('0'+n%10)) + s
		n /= 10
	}
	return s
}

// recordCollectionRun 台账绝不让主流程失败（与 TS recordCollectionRun 一致，调用方忽略错误）。
func (p *Postgres) recordCollectionRun(ctx context.Context, ws, platform, targetID, targetName, channel string, dates []*time.Time, items, created, updated int, note *string) error {
	var from, to *time.Time
	for _, d := range dates {
		if d == nil {
			continue
		}
		if from == nil || d.Before(*from) {
			c := *d
			from = &c
		}
		if to == nil || d.After(*to) {
			c := *d
			to = &c
		}
	}
	// 服务端空批次不记（TS 同口径）；本函数调用方均为用户触发通道，照记。
	_, err := p.Pool.Exec(ctx, `INSERT INTO "CollectionRun"(id,"workspaceId",scope,platform,"targetId","targetName",channel,"coveredFrom","coveredTo",items,created,updated,note) VALUES($1,$2,'self',$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)`,
		newCUIDish(), ws, platform, targetID, targetName, channel, from, to, items, created, updated, note)
	return err
}

func (p *Postgres) PrevFollowers(ctx context.Context, accountID, platform string) (*int, error) {
	var f *int
	err := p.Pool.QueryRow(ctx, `SELECT followers FROM "AccountDailyStat" WHERE "accountId"=$1 AND platform=$2 AND followers IS NOT NULL ORDER BY date DESC LIMIT 1`, accountID, platform).Scan(&f)
	if err != nil {
		return nil, nil
	}
	return f, nil
}

func (p *Postgres) IngestOwnAccount(ctx context.Context, accountID, platform string, stats []DailyStat, aud *AudienceBuckets, followersRejected bool, healthNote *string) (int, bool, error) {
	n := 0
	for _, st := range stats {
		f := st.Followers
		if followersRejected {
			f = nil
		}
		if f == nil && st.FollowerDelta == nil && st.Views == nil && st.Interactions == nil {
			continue
		}
		_, err := p.Pool.Exec(ctx, `INSERT INTO "AccountDailyStat"(id,"accountId",platform,date,followers,"followerDelta",views,interactions,source) VALUES($1,$2,$3,$4,$5,$6,$7,$8,'plugin')
			ON CONFLICT ("accountId",platform,date) DO UPDATE SET followers=COALESCE(EXCLUDED.followers,"AccountDailyStat".followers), "followerDelta"=COALESCE(EXCLUDED."followerDelta","AccountDailyStat"."followerDelta"), views=COALESCE(EXCLUDED.views,"AccountDailyStat".views), interactions=COALESCE(EXCLUDED.interactions,"AccountDailyStat".interactions), "updatedAt"=now()`,
			newCUIDish(), accountID, platform, st.Date, f, st.FollowerDelta, st.Views, st.Interactions)
		if err != nil {
			return n, false, err
		}
		n++
	}
	written := false
	if aud != nil && (len(aud.Gender) > 0 || len(aud.Age) > 0 || len(aud.Region) > 0 || len(aud.Interest) > 0) {
		g, _ := json.Marshal(aud.Gender)
		a, _ := json.Marshal(aud.Age)
		r, _ := json.Marshal(aud.Region)
		i, _ := json.Marshal(aud.Interest)
		// 逐维度合并：空维度保留旧值（PG 版先读旧行）
		var og, oa, orr, oi string
		err := p.Pool.QueryRow(ctx, `SELECT gender,age,region,interest FROM "AudienceProfile" WHERE "accountId"=$1 AND platform=$2`, accountID, platform).Scan(&og, &oa, &orr, &oi)
		if err == nil {
			if len(aud.Gender) == 0 {
				g = []byte(og)
			}
			if len(aud.Age) == 0 {
				a = []byte(oa)
			}
			if len(aud.Region) == 0 {
				r = []byte(orr)
			}
			if len(aud.Interest) == 0 {
				i = []byte(oi)
			}
		}
		if _, err := p.Pool.Exec(ctx, `INSERT INTO "AudienceProfile"(id,"accountId",platform,gender,age,region,interest,source) VALUES($1,$2,$3,$4,$5,$6,$7,'plugin')
			ON CONFLICT ("accountId",platform) DO UPDATE SET gender=EXCLUDED.gender, age=EXCLUDED.age, region=EXCLUDED.region, interest=EXCLUDED.interest, source='plugin', "updatedAt"=now()`,
			newCUIDish(), accountID, platform, string(g), string(a), string(r), string(i)); err != nil {
			return n, false, err
		}
		written = true
	}
	if n > 0 || written {
		var ws, name string
		if err := p.Pool.QueryRow(ctx, `SELECT "workspaceId",name FROM "CreatorAccount" WHERE id=$1`, accountID).Scan(&ws, &name); err == nil {
			var dates []*time.Time
			for _, st := range stats {
				if d, err := time.Parse("2006-01-02", st.Date); err == nil {
					c := d
					dates = append(dates, &c)
				}
			}
			var note *string
			parts := []string{}
			if written {
				if n > 0 {
					parts = append(parts, "含受众画像")
				} else {
					parts = append(parts, "仅受众画像（无时间区间）")
				}
			}
			if healthNote != nil && *healthNote != "" {
				parts = append(parts, *healthNote)
			}
			if len(parts) > 0 {
				s := strings.Join(parts, "；")
				note = &s
			}
			_ = p.recordCollectionRun(ctx, ws, platform, accountID, name, "plugin_backend", dates, n, n, 0, note)
		}
	}
	return n, written, nil
}

func (p *Postgres) ResolveDefaultAccount(ctx context.Context, ws string, bound *string) (string, error) {
	accs, err := p.ListAccounts(ctx, ws)
	if err != nil || len(accs) == 0 {
		return "", err
	}
	if bound != nil {
		for _, a := range accs {
			if a.ID == *bound {
				return a.ID, nil
			}
		}
		return "", nil
	}
	for _, a := range accs {
		if a.Status == "active" {
			return a.ID, nil
		}
	}
	return accs[0].ID, nil
}

func (p *Postgres) IngestInspiration(ctx context.Context, ws string, in Inspiration) (string, bool, int, error) {
	total := func() int {
		var n int
		_ = p.Pool.QueryRow(ctx, `SELECT count(*) FROM "InspirationItem" WHERE "workspaceId"=$1 AND state='open'`, ws).Scan(&n)
		return n
	}
	// 去重：有 URL 按 URL；无 URL 的评论类按 (source,title)
	if in.URL != nil {
		var id string
		err := p.Pool.QueryRow(ctx, `SELECT id FROM "InspirationItem" WHERE "workspaceId"=$1 AND url=$2 LIMIT 1`, ws, *in.URL).Scan(&id)
		if err == nil {
			_, _ = p.Pool.Exec(ctx, `UPDATE "InspirationItem" SET note=CASE WHEN $2<>'' THEN $2 ELSE note END, tags=CASE WHEN $3<>'[]' THEN $3 ELSE tags END, state='open' WHERE id=$1`, id, strOrEmpty(in.Note), mustJSON(in.Tags))
			return id, true, total(), nil
		}
	} else if in.Source == "comment" || in.Source == "rival-comment" {
		var id string
		err := p.Pool.QueryRow(ctx, `SELECT id FROM "InspirationItem" WHERE "workspaceId"=$1 AND source=$2 AND title=$3 LIMIT 1`, ws, in.Source, in.Title).Scan(&id)
		if err == nil {
			_, _ = p.Pool.Exec(ctx, `UPDATE "InspirationItem" SET note=CASE WHEN $2<>'' THEN $2 ELSE note END, state='open' WHERE id=$1`, id, strOrEmpty(in.Note))
			return id, true, total(), nil
		}
	}
	id := newCUIDish()
	if _, err := p.Pool.Exec(ctx, `INSERT INTO "InspirationItem"(id,"workspaceId","accountId",title,note,url,platform,author,source,tags,state) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,'open')`, id, ws, in.AccountID, in.Title, in.Note, in.URL, in.Platform, in.Author, in.Source, mustJSON(in.Tags)); err != nil {
		return "", false, 0, err
	}
	// prune：非评论留最近 200、评论留最近 60（按 createdAt；评论的 lastAskedAt 排序细节见 docs 未迁标注）
	_, _ = p.Pool.Exec(ctx, `DELETE FROM "InspirationItem" WHERE id IN (SELECT id FROM "InspirationItem" WHERE "workspaceId"=$1 AND state='open' AND source NOT IN ('comment','rival-comment') ORDER BY "createdAt" DESC OFFSET 200)`, ws)
	_, _ = p.Pool.Exec(ctx, `DELETE FROM "InspirationItem" WHERE id IN (SELECT id FROM "InspirationItem" WHERE "workspaceId"=$1 AND state='open' AND source IN ('comment','rival-comment') ORDER BY "lastAskedAt" DESC NULLS LAST, "createdAt" DESC OFFSET 60)`, ws)
	return id, false, total(), nil
}

func strOrEmpty(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
func mustJSON(v any) string {
	b, _ := json.Marshal(v)
	if b == nil {
		return "[]"
	}
	return string(b)
}

func (p *Postgres) ActiveParserRules(ctx context.Context) ([]ParserRule, string, error) {
	rows, err := p.Pool.Query(ctx, `SELECT platform,field,selectors,anchors,version,EXTRACT(EPOCH FROM "updatedAt") FROM "ParserRule" WHERE status='active' ORDER BY platform ASC, field ASC`)
	if err != nil {
		return nil, "", err
	}
	defer rows.Close()
	var out []ParserRule
	latest := float64(0)
	for rows.Next() {
		var r ParserRule
		var sel, anch string
		var epoch float64
		if err := rows.Scan(&r.Platform, &r.Field, &sel, &anch, &r.Version, &epoch); err != nil {
			return nil, "", err
		}
		_ = json.Unmarshal([]byte(sel), &r.Selectors)
		_ = json.Unmarshal([]byte(anch), &r.Anchors)
		if r.Selectors == nil {
			r.Selectors = []string{}
		}
		if r.Anchors == nil {
			r.Anchors = []string{}
		}
		if epoch > latest {
			latest = epoch
		}
		out = append(out, r)
	}
	ver := "0"
	if latest > 0 {
		ver = itoa(int(latest * 1000))
	}
	return out, ver, rows.Err()
}

func (p *Postgres) RecordParserIncident(ctx context.Context, ws, platform, scope, field, skeleton, screenshot, note string) (string, bool, error) {
	fp := platform + ":" + scope + ":" + field
	var id string
	var samples int
	err := p.Pool.QueryRow(ctx, `SELECT id,samples FROM "ParserIncident" WHERE fingerprint=$1 AND status IN ('open','proposed') ORDER BY "createdAt" DESC LIMIT 1`, fp).Scan(&id, &samples)
	if err == nil {
		if samples < 20 {
			samples++
		}
		_, err = p.Pool.Exec(ctx, `UPDATE "ParserIncident" SET samples=$2, skeleton=CASE WHEN skeleton='' THEN $3 ELSE skeleton END, screenshot=CASE WHEN screenshot='' THEN $4 ELSE screenshot END, note=CASE WHEN $5<>'' THEN $5 ELSE note END WHERE id=$1`, id, samples, skeleton, screenshot, note)
		return id, false, err
	}
	id = newCUIDish()
	_, err = p.Pool.Exec(ctx, `INSERT INTO "ParserIncident"(id,"workspaceId",platform,scope,field,fingerprint,skeleton,screenshot,note) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9)`, id, ws, platform, scope, field, fp, skeleton, screenshot, note)
	return id, err == nil, err
}

func (p *Postgres) EnsurePlatformRecipes(ctx context.Context, tenantID, ws string) error {
	for _, k := range RecipePlatforms {
		seed := PlatformRecipeSeeds[k]
		_, err := p.Pool.Exec(ctx, `INSERT INTO "ScrapeRecipe"(id,"tenantId","workspaceId",name,origin,"pathPattern",fields,rules,options,status,"createdBy","platformKey") VALUES($1,$2,$3,$4,$5,$6,$7,'[]','{}','learning','system:platform',$8) ON CONFLICT ("workspaceId","platformKey") DO NOTHING`, newCUIDish(), tenantID, ws, seed.Name, seed.Origin, seed.Path, PlatformRecipeFieldsJSON, k)
		if err != nil {
			return err
		}
	}
	return nil
}

func scanRecipe(rows interface{ Scan(...any) error }) (*ScrapeRecipeRow, error) {
	var r ScrapeRecipeRow
	if err := rows.Scan(&r.ID, &r.TenantID, &r.WorkspaceID, &r.Name, &r.Origin, &r.PathPattern, &r.RulesJSON, &r.OptionsJSON, &r.Status, &r.Version, &r.PlatformKey, &r.FailCount); err != nil {
		return nil, err
	}
	return &r, nil
}

const recipeCols = `id,"tenantId","workspaceId",name,origin,"pathPattern",rules,options,status,version,"platformKey","failCount"`

func (p *Postgres) ListScrapeRecipes(ctx context.Context, ws string) ([]ScrapeRecipeRow, error) {
	rows, err := p.Pool.Query(ctx, `SELECT `+recipeCols+` FROM "ScrapeRecipe" WHERE "workspaceId"=$1 AND status IN ('learning','active','broken') ORDER BY "updatedAt" DESC LIMIT 100`, ws)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ScrapeRecipeRow
	for rows.Next() {
		r, err := scanRecipe(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *r)
	}
	return out, rows.Err()
}

func (p *Postgres) GetScrapeRecipe(ctx context.Context, ws, id string) (*ScrapeRecipeRow, error) {
	r, err := scanRecipe(p.Pool.QueryRow(ctx, `SELECT `+recipeCols+` FROM "ScrapeRecipe" WHERE id=$1 AND "workspaceId"=$2`, id, ws))
	if err != nil {
		return nil, nil
	}
	return r, nil
}

func (p *Postgres) RecordScrapeResult(ctx context.Context, ws, id string, ok bool) (string, bool, error) {
	var fc int
	err := p.Pool.QueryRow(ctx, `SELECT "failCount" FROM "ScrapeRecipe" WHERE id=$1 AND "workspaceId"=$2`, id, ws).Scan(&fc)
	if err != nil {
		return "missing", false, nil
	}
	if ok {
		_, err = p.Pool.Exec(ctx, `UPDATE "ScrapeRecipe" SET "failCount"=0,status='active',"lastOkAt"=now() WHERE id=$1`, id)
		return "active", false, err
	}
	next := fc + 1
	broken := next >= 3
	if broken {
		_, err = p.Pool.Exec(ctx, `UPDATE "ScrapeRecipe" SET "failCount"=$2,status='broken',"lastFailAt"=now() WHERE id=$1`, id, next)
		return "broken", true, err
	}
	_, err = p.Pool.Exec(ctx, `UPDATE "ScrapeRecipe" SET "failCount"=$2,"lastFailAt"=now() WHERE id=$1`, id, next)
	return "active", false, err
}

func (p *Postgres) SaveScrapeRecord(ctx context.Context, tenantID, ws, recipeID, url string, values map[string]string, rows []map[string]string, want int) (bool, int, int, error) {
	got := len(values)
	if got == 0 && len(rows) == 0 {
		return false, 0, 0, nil
	}
	if len(url) > 500 {
		url = url[:500]
	}
	if want < got {
		want = got
	}
	_, err := p.Pool.Exec(ctx, `INSERT INTO "ScrapeRecord"(id,"tenantId","workspaceId","recipeId",url,values,rows,"rowCount",got,want,channel) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,'plugin_home')`, newCUIDish(), tenantID, ws, recipeID, url, mustJSON(values), mustJSON(rows), len(rows), got, want)
	if err != nil {
		return false, got, len(rows), nil // TS 同口径：落库失败不抛，只回 saved:false
	}
	return true, got, len(rows), nil
}

func (p *Postgres) SiteRemovalRequested(ctx context.Context, origin string) (bool, error) {
	host := canonicalHost(origin)
	if host == "" {
		return false, nil
	}
	rows, err := p.Pool.Query(ctx, `SELECT handle FROM "DataRemovalRequest" WHERE kind='site' AND status IN ('pending','verified','removed')`)
	if err != nil {
		// 表/状态口径与 TS BLOCKING_STATUSES 若有出入会报错；fail-open 会漏停采，改为 fail-closed 由调用方 500？此处返回错误让 handler 明确失败
		return false, err
	}
	defer rows.Close()
	for rows.Next() {
		var h string
		if err := rows.Scan(&h); err != nil {
			return false, err
		}
		asked := canonicalHost(h)
		if asked == "" {
			continue
		}
		if asked == host {
			return true, nil
		}
		if strings.HasSuffix(host, "."+asked) {
			return true, nil
		}
	}
	return false, rows.Err()
}

func canonicalHost(s string) string {
	s = strings.TrimSpace(strings.ToLower(s))
	s = strings.TrimPrefix(s, "https://")
	s = strings.TrimPrefix(s, "http://")
	s = strings.Split(s, "/")[0]
	s = strings.Split(s, ":")[0]
	return strings.TrimPrefix(s, "www.")
}

func (p *Postgres) PlatformRecipeFor(ctx context.Context, tenantID, ws, platform string) (*ScrapeRecipeRow, error) {
	_ = p.EnsurePlatformRecipes(ctx, tenantID, ws)
	r, err := scanRecipe(p.Pool.QueryRow(ctx, `SELECT `+recipeCols+` FROM "ScrapeRecipe" WHERE "workspaceId"=$1 AND "platformKey"=$2 AND status IN ('learning','active','broken') LIMIT 1`, ws, platform))
	if err != nil {
		return nil, nil
	}
	return r, nil
}
