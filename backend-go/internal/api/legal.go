package api

// 公开法务提交面：POST /api/legal/data-removal（对位 TS data-request 的 Server Action
// actSubmitDataRemoval）。Astro 静态法务页的表单调这个端点；口径（校验/归一/去重/
// 限流 5 次每小时每 IP）逐条照 TS，不放宽。

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"iyunci.cn/beacon/internal/httpx"
	"iyunci.cn/beacon/internal/store"
)

var removalHits = struct {
	sync.Mutex
	m map[string][]time.Time
}{m: map[string][]time.Time{}}

// removalAllow 每 IP 每小时 5 次（对位 TS checkRateLimit legal:removal）。
func removalAllow(ip string, now time.Time) bool {
	removalHits.Lock()
	defer removalHits.Unlock()
	cut := now.Add(-time.Hour)
	keep := removalHits.m[ip][:0]
	for _, t := range removalHits.m[ip] {
		if t.After(cut) {
			keep = append(keep, t)
		}
	}
	if len(keep) >= 5 {
		removalHits.m[ip] = keep
		return false
	}
	removalHits.m[ip] = append(keep, now)
	return true
}

func (a *App) legalDataRemovalPost(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	ls, ok := a.Store.(store.LegalRemovalStore)
	if !ok {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
		return
	}
	ip := r.RemoteAddr
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		ip = strings.TrimSpace(strings.Split(xff, ",")[0])
	}
	if !removalAllow(ip, time.Now()) {
		httpx.JSON(w, 429, map[string]any{"ok": false, "error": "提交过于频繁，请稍后再试；如有紧急情况请直接联系客服"})
		return
	}
	raw, _ := io.ReadAll(io.LimitReader(r.Body, 32768))
	var b struct {
		Platform    string `json:"platform"`
		Handle      string `json:"handle"`
		Contact     string `json:"contact"`
		Reason      string `json:"reason"`
		Kind        string `json:"kind"`
		CommentText string `json:"commentText"`
	}
	if err := json.Unmarshal(raw, &b); err != nil {
		httpx.JSON(w, 400, map[string]any{"ok": false, "error": "提交内容不对，请检查后重试"})
		return
	}
	platform := strings.TrimSpace(b.Platform)
	handle := truncRunes(strings.TrimSpace(b.Handle), 200)
	contact := truncRunes(strings.TrimSpace(b.Contact), 100)
	reason := truncRunes(strings.TrimSpace(b.Reason), 1000)
	// 白名单三选一（对位 TS）：comment/site 之外一律 account，不 fail-open 到更大权限。
	kind := store.RemovalKindAccount
	if b.Kind == store.RemovalKindComment {
		kind = store.RemovalKindComment
	} else if b.Kind == store.RemovalKindSite {
		kind = store.RemovalKindSite
	}
	commentText := truncRunes(strings.TrimSpace(b.CommentText), store.MaxRemovalCommentText)

	fail := func(msg string) { httpx.JSON(w, 400, map[string]any{"ok": false, "error": msg}) }
	if kind != store.RemovalKindSite && !store.RemovalPlatforms[platform] {
		fail("请选择有效平台")
		return
	}
	if len([]rune(handle)) < 2 {
		switch kind {
		case store.RemovalKindComment:
			fail("请填写评论所在的作品链接")
		case store.RemovalKindSite:
			fail("请填写你的网站域名")
		default:
			fail("请填写被监控账号的主页链接或标识")
		}
		return
	}
	if kind == store.RemovalKindSite && store.CanonicalRemovalSite(handle) == "" {
		fail("没认出这是个域名，请填 example.com 这样的形式")
		return
	}
	if len([]rune(contact)) < 4 {
		fail("请留下有效联系方式，便于我们回复处理结果")
		return
	}
	if kind == store.RemovalKindComment && len([]rune(commentText)) < 5 {
		fail("请填写你那条评论的原文（至少 5 个字），我们靠它定位要删的那一条")
		return
	}

	row := store.RemovalRequestRow{Contact: contact, Reason: reason, Kind: kind, CommentText: commentText}
	switch kind {
	case store.RemovalKindComment:
		// comment 类不归一：handle 是作品链接，归一会误伤作品作者（TS 同口径）。
		row.Platform, row.Handle = platform, handle
	case store.RemovalKindSite:
		row.Platform, row.Handle = store.RemovalSitePlatform, store.CanonicalRemovalSite(handle)
	default:
		row.Platform, row.Handle = store.NormalizeRemovalTarget(platform, handle)
	}
	exists, err := ls.RemovalPendingExists(r.Context(), row)
	if err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
		return
	}
	if exists {
		switch kind {
		case store.RemovalKindComment:
			fail("你已提交过这条评论的删除申请，我们正在处理中")
		case store.RemovalKindSite:
			fail("你已提交过这个站点的停采申请，我们正在处理中")
		default:
			fail("你已提交过该账号的移除申请，我们正在处理中")
		}
		return
	}
	if err := ls.CreateRemovalRequest(r.Context(), row); err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
		return
	}
	httpx.JSON(w, 200, map[string]any{"ok": true})
}
