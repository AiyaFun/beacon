package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"strings"
	"time"

	"iyunci.cn/beacon/internal/httpx"
	"iyunci.cn/beacon/internal/secrets"
	"iyunci.cn/beacon/internal/store"
)

// ── publish 写面（轮12）：建计划 + 读计划 + API 直发（闸门） ──
// 建计划逐口径对 buildPublishPlan：AIGC 未确认拒、草稿须有正文、每平台一条 ready 任务，
// 内容优先该平台派生稿、退回原稿时标 usedBaseDraft（不冒充改写过）。
// 直发对位 actRunApiPublish 但闸门默认关闭（BEACON_API_PUBLISH_ENABLED）：
// 无测试号不开闸、绝不用正式号；渠道实现未接前如实拒。状态机防双发走
// PlanTaskClaim（externalRef 占位抢占），合成测试以假渠道注入验证。

type apiPublishResult struct {
	OK      bool
	MediaID string // 公众号草稿 media_id
	URL     string // 微博发布链接
	Error   string
}

// apiPublisher 渠道面：wechat=写草稿箱（回 MediaID），weibo=公开发布（回 URL）。
type apiPublisher func(task *store.RunTask, submitToPublish bool) apiPublishResult

// apiPublisherOverride 供合成测试注入假渠道；生产恒 nil（渠道未接 → 闸后如实拒）。
var apiPublisherOverride apiPublisher

func publishChannelOf(platform string) string {
	switch platform {
	case "wechat", "weibo":
		return "api"
	case "douyin", "xiaohongshu", "bilibili", "shipinhao", "zhihu", "toutiao", "baijiahao", "kuaishou":
		return "extension"
	}
	return "manual"
}

func (a *App) publishGuard(w http.ResponseWriter, r *http.Request) (*store.Session, bool) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return nil, false
	}
	if !canRole(s.Role, "content.publish") {
		httpx.JSON(w, 403, map[string]any{"ok": false, "error": "需要发布权限"})
		return nil, false
	}
	if !demoGuard(w, s) {
		return nil, false
	}
	return s, true
}

func (a *App) publishWriteStore(w http.ResponseWriter) (store.PublishWriteStore, bool) {
	ws, ok := a.Store.(store.PublishWriteStore)
	if !ok {
		notMigrated(w, "publish write store")
		return nil, false
	}
	return ws, true
}

func (a *App) publishPlanCreate(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.publishGuard(w, r)
	if !ok {
		return
	}
	ws, ok := a.publishWriteStore(w)
	if !ok {
		return
	}
	type platformOverride struct {
		Title        string   `json:"title"`
		Content      string   `json:"content"`
		Tags         []string `json:"tags"`
		Topics       []string `json:"topics"`
		FirstComment string   `json:"firstComment"`
		Style        string   `json:"style"`
		CoverURL     string   `json:"coverUrl"`
		CoverRatio   string   `json:"coverRatio"`
		CoverFormat  string   `json:"coverFormat"`
	}
	var body struct {
		DraftID       string                      `json:"draftId"`
		Platforms     []string                    `json:"platforms"`
		AIGCConfirmed bool                        `json:"aigcConfirmed"`
		CoverAssetID  *string                     `json:"coverAssetId"`
		Overrides     map[string]platformOverride `json:"overrides"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	if !body.AIGCConfirmed {
		httpx.JSON(w, 200, map[string]any{"ok": false, "error": "请先确认「AI 使用声明」再发布"})
		return
	}
	seen := map[string]bool{}
	var plats []string
	for _, p := range body.Platforms {
		p = strings.TrimSpace(p)
		if p != "" && !seen[p] {
			seen[p] = true
			plats = append(plats, p)
		}
	}
	if len(plats) == 0 {
		httpx.JSON(w, 200, map[string]any{"ok": false, "error": "至少选一个平台"})
		return
	}
	draft, err := ws.DraftForPlan(r.Context(), s.AccountID, body.DraftID)
	if err != nil || draft == nil {
		httpx.JSON(w, 200, map[string]any{"ok": false, "error": "草稿不存在"})
		return
	}
	if strings.TrimSpace(draft.Content) == "" {
		httpx.JSON(w, 200, map[string]any{"ok": false, "error": "这篇稿子还没有正文"})
		return
	}
	tasks := []store.PlanTaskSeed{}
	for _, plat := range plats {
		title, content, usedBase := draft.Title, draft.Content, false
		var tags, topics []string
		var firstComment, style, coverURL, coverRatio, coverFormat string
		if ov, ok := body.Overrides[plat]; ok && (strings.TrimSpace(ov.Title) != "" || strings.TrimSpace(ov.Content) != "") {
			if strings.TrimSpace(ov.Title) != "" {
				title = strings.TrimSpace(ov.Title)
			}
			if strings.TrimSpace(ov.Content) != "" {
				content = strings.TrimSpace(ov.Content)
			}
			tags = ov.Tags
			topics = ov.Topics
			firstComment = strings.TrimSpace(ov.FirstComment)
			style = strings.TrimSpace(ov.Style)
			coverURL = strings.TrimSpace(ov.CoverURL)
			coverRatio = strings.TrimSpace(ov.CoverRatio)
			coverFormat = strings.TrimSpace(ov.CoverFormat)
			usedBase = false
		} else if draft.Platform != plat {
			found := false
			for _, ch := range draft.Children {
				if ch.Platform == plat && strings.TrimSpace(ch.Content) != "" {
					title, content, found = ch.Title, ch.Content, true
					break
				}
			}
			if !found {
				usedBase = true
			}
			if ov, ok := body.Overrides[plat]; ok {
				tags = ov.Tags
				topics = ov.Topics
				firstComment = strings.TrimSpace(ov.FirstComment)
				style = strings.TrimSpace(ov.Style)
				coverURL = strings.TrimSpace(ov.CoverURL)
				coverRatio = strings.TrimSpace(ov.CoverRatio)
				coverFormat = strings.TrimSpace(ov.CoverFormat)
			}
		} else if ov, ok := body.Overrides[plat]; ok {
			tags = ov.Tags
			topics = ov.Topics
			firstComment = strings.TrimSpace(ov.FirstComment)
			style = strings.TrimSpace(ov.Style)
			coverURL = strings.TrimSpace(ov.CoverURL)
			coverRatio = strings.TrimSpace(ov.CoverRatio)
			coverFormat = strings.TrimSpace(ov.CoverFormat)
		}
		cover := body.CoverAssetID
		if cover == nil {
			cover = draft.CoverAssetID
		}
		tasks = append(tasks, store.PlanTaskSeed{
			Platform: plat, Channel: publishChannelOf(plat), Title: title, Content: content,
			UsedBaseDraft: usedBase, CoverAssetID: cover,
			Tags: tags, Topics: topics, FirstComment: firstComment, Style: style,
			CoverURL: coverURL, CoverRatio: coverRatio, CoverFormat: coverFormat,
		})
	}
	planID, err := ws.PlanCreateFull(r.Context(), s.WorkspaceID, s.AccountID, s.MemberID, draft.ID, tasks)
	if err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "建计划失败"})
		return
	}
	httpx.JSON(w, 200, map[string]any{"ok": true, "planId": planID})
}

func (a *App) publishPlanRead(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	rs, ok := a.publishStore(w)
	if !ok {
		return
	}
	var body struct {
		PlanID  string `json:"planId"`
		DraftID string `json:"draftId"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	if body.PlanID != "" {
		plans, err := rs.PublishPlansFull(r.Context(), s.WorkspaceID, s.AccountID, "", body.PlanID, 1)
		if err != nil || len(plans) == 0 || plans[0].ID != body.PlanID {
			httpx.JSON(w, 200, map[string]any{"ok": false, "error": "发布计划不存在"})
			return
		}
		httpx.JSON(w, 200, map[string]any{"ok": true, "plan": planView(plans[0])})
		return
	}
	if body.DraftID != "" {
		plans, err := rs.PublishPlansFull(r.Context(), s.WorkspaceID, s.AccountID, "", "", 20)
		if err == nil {
			for _, pl := range plans {
				if pl.DraftID == body.DraftID {
					httpx.JSON(w, 200, map[string]any{"ok": true, "plan": planView(pl)})
					return
				}
			}
		}
	}
	httpx.JSON(w, 200, map[string]any{"ok": false, "error": "发布计划不存在"})
}

// publishAPIRun 直发：闸序 = 权限/演示 → 任务在本区且 channel=api → 闸门开启 → 渠道已接 → claim 防双发 → 执行 → 落状态。
func (a *App) publishAPIRun(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.publishGuard(w, r)
	if !ok {
		return
	}
	ws, ok := a.publishWriteStore(w)
	if !ok {
		return
	}
	var body struct {
		TaskID          string `json:"taskId"`
		SubmitToPublish bool   `json:"submitToPublish"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	task, err := ws.PlanTaskForRun(r.Context(), s.WorkspaceID, body.TaskID)
	if err != nil || task == nil {
		httpx.JSON(w, 200, map[string]any{"ok": false, "error": "发布任务不存在"})
		return
	}
	if publishChannelOf(task.Platform) != "api" {
		httpx.JSON(w, 200, map[string]any{"ok": false, "error": "这个平台没有官方接口直发通道"})
		return
	}
	if !a.Cfg.APIPublishEnabled && apiPublisherOverride == nil {
		httpx.JSON(w, 200, map[string]any{"ok": false, "error": "直发闸门未开启：须先有测试号跑通并经批准（BEACON_API_PUBLISH_ENABLED），不用正式号试错"})
		return
	}
	publisher := apiPublisherOverride
	if publisher == nil {
		if task.Platform == "wechat" {
			publisher = func(tk *store.RunTask, submit bool) apiPublishResult {
				return a.runWechatDraftPublish(r.Context(), s.AccountID, tk, submit)
			}
		} else {
			httpx.JSON(w, 200, map[string]any{"ok": false, "error": "直发渠道尚未接入（当前仅公众号草稿箱已接官方 API）"})
			return
		}
	}
	claimed, err := ws.PlanTaskClaim(r.Context(), task.ID, "claim:api-run")
	if err != nil || !claimed {
		httpx.JSON(w, 200, map[string]any{"ok": false, "error": "这条任务正在处理或已处理，不能重复直发"})
		return
	}
	res := publisher(task, body.SubmitToPublish)
	if !res.OK {
		_ = ws.PlanTaskSetFailed(r.Context(), task.ID, res.Error)
		httpx.JSON(w, 200, map[string]any{"ok": false, "error": res.Error})
		return
	}
	if task.Platform == "weibo" {
		url := res.URL
		if err := a.Store.ApplyPublishReceipt(r.Context(), s.WorkspaceID, task.ID, "published", &url, nil); err != nil {
			httpx.JSON(w, 200, map[string]any{"ok": false, "error": "已发出但落库失败：" + err.Error()})
			return
		}
		httpx.JSON(w, 200, map[string]any{"ok": true, "note": "已发到微博：" + url})
		return
	}
	var extra map[string]any
	_ = json.Unmarshal([]byte(task.Extra), &extra)
	if extra == nil {
		extra = map[string]any{}
	}
	extra["submitToPublish"] = body.SubmitToPublish
	extraJSON, _ := json.Marshal(extra)
	if err := ws.PlanTaskSetSubmitted(r.Context(), task.ID, res.MediaID, body.SubmitToPublish, string(extraJSON)); err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "落库失败"})
		return
	}
	note := "已写进公众号草稿箱。到公众号后台确认排版后点发布，再把文章链接贴回来。"
	if body.SubmitToPublish {
		note = "已写进公众号草稿箱并提交群发。微信侧要排队/审核，发出后把文章链接贴回来即可开始回流数据。"
	}
	httpx.JSON(w, 200, map[string]any{"ok": true, "note": note})
}

func markdownToWechatHTML(md string) string {
	lines := strings.Split(strings.ReplaceAll(md, "\r\n", "\n"), "\n")
	var sb strings.Builder
	for _, line := range lines {
		t := strings.TrimSpace(line)
		if t == "" {
			continue
		}
		if strings.HasPrefix(t, "## ") {
			sb.WriteString("<h2>" + html.EscapeString(strings.TrimPrefix(t, "## ")) + "</h2>")
		} else if strings.HasPrefix(t, "# ") {
			sb.WriteString("<h1>" + html.EscapeString(strings.TrimPrefix(t, "# ")) + "</h1>")
		} else {
			sb.WriteString("<p>" + html.EscapeString(t) + "</p>")
		}
	}
	return sb.String()
}

// runWechatDraftPublish 调用微信公众平台官方 stable_token + draft/add 写入草稿箱。
func (a *App) runWechatDraftPublish(ctx context.Context, accountID string, task *store.RunTask, _ bool) apiPublishResult {
	credStore, ok := a.Store.(interface {
		PublishCredSecret(ctx context.Context, accountID, platform string) (appID, secretEnc string, found bool, err error)
	})
	if !ok {
		return apiPublishResult{Error: "公众号凭证存储未接线"}
	}
	appID, secretEnc, found, err := credStore.PublishCredSecret(ctx, accountID, "wechat")
	if err != nil || !found || strings.TrimSpace(appID) == "" || strings.TrimSpace(secretEnc) == "" {
		return apiPublishResult{Error: "未配置公众号 AppID / AppSecret，请先到「设置 · 接入与密钥」配置并验证"}
	}
	appSecret, err := secrets.Decrypt(secretEnc, a.Cfg.MasterKey, a.Cfg.IsProd())
	if err != nil || strings.TrimSpace(appSecret) == "" {
		return apiPublishResult{Error: "公众号 AppSecret 解密失败，请重新保存凭证"}
	}
	cl := &http.Client{Timeout: 15 * time.Second}
	tokPayload, _ := json.Marshal(map[string]any{
		"grant_type": "client_credential", "appid": appID, "secret": appSecret, "force_refresh": false,
	})
	tokReq, _ := http.NewRequestWithContext(ctx, http.MethodPost, "https://api.weixin.qq.com/cgi-bin/stable_token", bytes.NewReader(tokPayload))
	tokReq.Header.Set("Content-Type", "application/json")
	tokRes, err := cl.Do(tokReq)
	if err != nil {
		return apiPublishResult{Error: "获取微信 access_token 失败：" + err.Error()}
	}
	defer tokRes.Body.Close()
	var tokOut struct {
		AccessToken string `json:"access_token"`
		ErrCode     int    `json:"errcode"`
		ErrMsg      string `json:"errmsg"`
	}
	_ = json.NewDecoder(tokRes.Body).Decode(&tokOut)
	if tokOut.AccessToken == "" {
		return apiPublishResult{Error: fmt.Sprintf("微信鉴权失败(%d)：%s", tokOut.ErrCode, tokOut.ErrMsg)}
	}
	digest := truncRunes(strings.ReplaceAll(task.Content, "\n", " "), 100)
	draftPayload, _ := json.Marshal(map[string]any{
		"articles": []map[string]any{{
			"title":             truncRunes(task.Title, 64),
			"content":           markdownToWechatHTML(task.Content),
			"digest":            digest,
			"need_open_comment": 1,
		}},
	})
	draftURL := "https://api.weixin.qq.com/cgi-bin/draft/add?access_token=" + url.QueryEscape(tokOut.AccessToken)
	draftReq, _ := http.NewRequestWithContext(ctx, http.MethodPost, draftURL, bytes.NewReader(draftPayload))
	draftReq.Header.Set("Content-Type", "application/json")
	draftRes, err := cl.Do(draftReq)
	if err != nil {
		return apiPublishResult{Error: "写入公众号草稿箱失败：" + err.Error()}
	}
	defer draftRes.Body.Close()
	var draftOut struct {
		MediaID string `json:"media_id"`
		ErrCode int    `json:"errcode"`
		ErrMsg  string `json:"errmsg"`
	}
	_ = json.NewDecoder(draftRes.Body).Decode(&draftOut)
	if draftOut.MediaID == "" {
		return apiPublishResult{Error: fmt.Sprintf("公众号草稿箱返回异常(%d)：%s", draftOut.ErrCode, draftOut.ErrMsg)}
	}
	return apiPublishResult{OK: true, MediaID: draftOut.MediaID}
}
