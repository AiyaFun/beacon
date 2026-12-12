package api

// studio 域读面（轮8）：对位 TS studio/page.tsx 两波取数。
// 列表只回轻字段（正文只取选中稿近 10 版）；封面工位/配图的生成侧走既有端点与闸门，
// 形象库与配图列表未随迁的部分如实标出（见卡点），不假造。

import (
	"context"
	"net/http"
	"os"

	"iyunci.cn/beacon/internal/httpx"
	"iyunci.cn/beacon/internal/store"
)

func (a *App) studioOverview(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	rs, ok := a.Store.(store.StudioReadStore)
	if !ok {
		notMigrated(w, "studio read store")
		return
	}
	ctx := r.Context()
	drafts, err := rs.DraftsListLite(ctx, s.AccountID)
	if err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
		return
	}
	q := r.URL.Query()
	draftParam, topicParam := q.Get("draft"), q.Get("topicId")

	draftsOut := []map[string]any{}
	ids := map[string]bool{}
	for _, d := range drafts {
		ids[d.ID] = true
		var latest any
		if d.VersionCount > 0 {
			latest = map[string]any{"seq": d.LatestSeq, "authorType": d.LatestAuthor, "createdAt": d.LatestAt}
		}
		draftsOut = append(draftsOut, map[string]any{
			"id": d.ID, "title": d.Title, "status": d.Status, "platform": d.Platform,
			"topicId": d.TopicID, "parentDraftId": d.ParentDraftID, "coverAssetId": d.CoverAssetID,
			"updatedAt": d.UpdatedAt, "versionCount": d.VersionCount, "latest": latest,
		})
	}

	// fromTopic：选题带入（已有草稿直接定位，没有则 pendingTopic 交给生成按钮）
	var fromTopic, pendingTopic any
	selectedID := ""
	if topicParam != "" {
		if trs, ok2 := a.Store.(store.TopicsReadStore); ok2 {
			topics, _ := trs.TopicsFullByAccount(ctx, s.AccountID)
			for _, t := range topics {
				if t.ID == topicParam {
					fromTopic = map[string]any{"id": t.ID, "title": t.Title, "angle": t.Angle}
					for _, d := range drafts {
						if d.TopicID != nil && *d.TopicID == t.ID {
							selectedID = d.ID
						}
					}
					if selectedID == "" {
						pendingTopic = fromTopic
					}
				}
			}
		}
	}
	if draftParam != "" && ids[draftParam] {
		selectedID = draftParam
	}
	if selectedID == "" && len(drafts) > 0 {
		selectedID = drafts[0].ID
	}

	versions := []map[string]any{}
	var family []store.FamilyMember
	advisor := map[string]any{"sessions": 0, "adopted": 0}
	if selectedID != "" {
		vs, _ := rs.VersionsRecent(ctx, selectedID, 10)
		for _, v := range vs {
			versions = append(versions, map[string]any{"seq": v.Seq, "authorType": v.AuthorType, "content": v.Content, "diff": v.Diff})
		}
		family, _ = rs.DraftFamilyOf(ctx, s.AccountID, selectedID)
		sessions, adopted, _ := rs.AdvisorCounts(ctx, s.AccountID, selectedID)
		advisor = map[string]any{"sessions": sessions, "adopted": adopted}
	}
	if family == nil {
		family = []store.FamilyMember{}
	}
	materials, _ := rs.MaterialsLite(ctx, s.AccountID, 12)
	matOut := []map[string]any{}
	for _, m := range materials {
		matOut = append(matOut, map[string]any{"id": m.ID, "type": m.Type, "content": m.Content})
	}
	skills, _ := rs.InstalledSkillsLite(ctx, s.TenantID)
	skillOut := []map[string]any{}
	for _, sk := range skills {
		skillOut = append(skillOut, map[string]any{"id": sk.ID, "slug": sk.Slug, "name": sk.Name, "emoji": sk.Emoji, "platform": sk.Platform, "description": sk.Description, "outputKind": sk.OutputKind})
	}
	styles, _ := rs.CoverStylePresets(ctx, s.WorkspaceID, 20)
	owned := map[string]bool{}
	if ss, ok2 := a.Store.(store.StudioStore); ok2 {
		platforms, _, _ := ss.AccountPersonaPlatforms(ctx, s.AccountID)
		for _, p := range platforms {
			owned[p] = true
		}
	}
	httpx.JSON(w, 200, map[string]any{
		"ok": true, "drafts": draftsOut, "selectedId": selectedID,
		"versions": versions, "family": family, "advisor": advisor,
		"materials": matOut, "skills": skillOut, "stylePresets": styles,
		"fromTopic": fromTopic, "pendingTopic": pendingTopic,
		"imageConfigured": a.imageConfiguredFor(ctx, s.TenantID),
	})
}

// imageReady 与一键体检同口径：路由到 doubao 的生图渠道，或平台 env 生图配置齐全。
func (a *App) imageConfiguredFor(ctx context.Context, tenantID string) bool {
	if os.Getenv("BEACON_IMAGE_LLM_MODEL") != "" && (os.Getenv("BEACON_IMAGE_LLM_API_KEY") != "" || os.Getenv("BEACON_DEFAULT_LLM_API_KEY") != "") {
		return true
	}
	ss, ok := a.Store.(interface {
		ProvidersForLLM(context.Context, string) ([]store.KeysProvider, error)
	})
	if !ok {
		return false
	}
	rows, err := ss.ProvidersForLLM(ctx, tenantID)
	if err != nil {
		return false
	}
	for _, p := range rows {
		if parseRouting(p.Routing)["image"] == p.ID && p.Vendor == "doubao" {
			return true
		}
	}
	return false
}
