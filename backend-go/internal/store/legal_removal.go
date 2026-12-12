package store

// 数据移除申请提交面（对位 TS app/(public)/legal/data-request/actions.ts + lib/legal/removal.ts）。
// 公开未登录写入口：只向全局 DataRemovalRequest 增一条 pending 记录；执行闸
// （SiteRemovalRequested / 采集侧停采）已在 extension 侧承接，本文件只管「收得对」：
// 校验、归一（与 CompetitorAccount.handle 同口径）、去重。

import (
	"context"
	"net/url"
	"regexp"
	"strings"
)

const (
	RemovalKindAccount  = "account"
	RemovalKindComment  = "comment"
	RemovalKindSite     = "site"
	RemovalSitePlatform = "site"
	// MaxRemovalCommentText 与 TS MAX_COMMENT_TEXT_LEN 同为 300。
	MaxRemovalCommentText = 300
)

// RemovalPlatforms 与 TS lib/constants PLATFORMS 键一致（提交面平台白名单）。
var RemovalPlatforms = map[string]bool{
	"douyin": true, "xiaohongshu": true, "wechat": true, "bilibili": true,
	"shipinhao": true, "x": true, "youtube": true, "tiktok": true,
	"weibo": true, "zhihu": true, "toutiao": true, "baijiahao": true, "kuaishou": true,
}

// RemovalRequestRow 是一条待落库的申请（已归一）。
type RemovalRequestRow struct {
	Platform    string
	Handle      string
	Contact     string
	Reason      string
	Kind        string
	CommentText string
}

// LegalRemovalStore 移除申请写面。
type LegalRemovalStore interface {
	// RemovalPendingExists 同 (platform, handle, contact, kind[, commentText]) 是否已有 pending。
	RemovalPendingExists(ctx context.Context, row RemovalRequestRow) (bool, error)
	CreateRemovalRequest(ctx context.Context, row RemovalRequestRow) error
}

var ytChannelIDRe = regexp.MustCompile(`^UC[\w-]{20,}$`)

func removalLoose(platform, handle string) bool {
	switch platform {
	case "x", "tiktok":
		return true
	case "youtube":
		return !ytChannelIDRe.MatchString(strings.TrimLeft(handle, "@"))
	}
	return false
}

// CanonicalRemovalHandle 归一到入库形状（对位 TS canonicalRemovalHandle）。
func CanonicalRemovalHandle(platform, rawHandle string) string {
	h := strings.TrimSpace(rawHandle)
	if h == "" || !removalLoose(platform, h) {
		return h
	}
	bare := strings.ToLower(strings.TrimLeft(h, "@"))
	if platform == "youtube" {
		return "@" + bare
	}
	return bare
}

func removalSafeDecode(s string) string {
	if d, err := url.PathUnescape(s); err == nil {
		return d
	}
	return s
}

var xReserved = map[string]bool{
	"home": true, "search": true, "explore": true, "notifications": true, "messages": true,
	"i": true, "settings": true, "compose": true, "hashtag": true, "about": true, "tos": true, "privacy": true,
}

var digitsRe = regexp.MustCompile(`^\d+$`)
var digits5Re = regexp.MustCompile(`^\d{5,}$`)

// ParseCompetitorURL 对位 TS parseCompetitorUrl：识别不了返回 ("","",false)。
func ParseCompetitorURL(input string) (string, string, bool) {
	raw := strings.TrimSpace(input)
	if raw == "" {
		return "", "", false
	}
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "", "", false
	}
	host := strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
	var segs []string
	for _, s := range strings.Split(u.Path, "/") {
		if s = strings.TrimSpace(s); s != "" {
			segs = append(segs, s)
		}
	}
	seg := func(i int) string {
		if i < len(segs) {
			return segs[i]
		}
		return ""
	}
	hostIs := func(d string) bool { return host == d || strings.HasSuffix(host, "."+d) }

	switch {
	case hostIs("bilibili.com"):
		if strings.HasPrefix(host, "space.") && digitsRe.MatchString(seg(0)) {
			return "bilibili", seg(0), true
		}
		if seg(0) == "space" && digitsRe.MatchString(seg(1)) {
			return "bilibili", seg(1), true
		}
		for _, s := range segs {
			if digitsRe.MatchString(s) {
				return "bilibili", s, true
			}
		}
	case hostIs("douyin.com"):
		for i, s := range segs {
			if s == "user" && seg(i+1) != "" {
				if d, err := url.PathUnescape(seg(i + 1)); err == nil {
					return "douyin", d, true
				}
				return "douyin", seg(i + 1), true
			}
		}
	case hostIs("xiaohongshu.com"):
		for i, s := range segs {
			if s == "profile" && seg(i+1) != "" {
				return "xiaohongshu", seg(i + 1), true
			}
		}
	case hostIs("youtube.com"):
		if strings.HasPrefix(seg(0), "@") {
			return "youtube", removalSafeDecode(seg(0)), true
		}
		if (seg(0) == "channel" || seg(0) == "user" || seg(0) == "c") && seg(1) != "" {
			return "youtube", removalSafeDecode(seg(1)), true
		}
	case hostIs("tiktok.com"):
		if strings.HasPrefix(seg(0), "@") {
			if name := removalSafeDecode(strings.TrimPrefix(seg(0), "@")); name != "" {
				return "tiktok", name, true
			}
		}
	case hostIs("x.com") || hostIs("twitter.com"):
		name := strings.TrimPrefix(seg(0), "@")
		if name != "" && !xReserved[strings.ToLower(name)] {
			return "x", name, true
		}
	case hostIs("weibo.com") || hostIs("weibo.cn"):
		if (seg(0) == "u" || seg(0) == "profile") && digits5Re.MatchString(seg(1)) {
			return "weibo", seg(1), true
		}
		if seg(0) == "n" && seg(1) != "" {
			return "weibo", removalSafeDecode(seg(1)), true
		}
		if digits5Re.MatchString(seg(0)) && len(segs) == 1 {
			return "weibo", seg(0), true
		}
	case hostIs("kuaishou.com"):
		if seg(0) == "profile" && seg(1) != "" {
			return "kuaishou", removalSafeDecode(seg(1)), true
		}
	case hostIs("zhihu.com"):
		if (seg(0) == "people" || seg(0) == "org") && seg(1) != "" {
			return "zhihu", removalSafeDecode(seg(1)), true
		}
	case hostIs("toutiao.com"):
		for i, s := range segs {
			if seg(0) == "c" && seg(1) == "user" && s == "token" && seg(i+1) != "" {
				return "toutiao", seg(i + 1), true
			}
		}
	case host == "author.baidu.com":
		if seg(0) == "home" && seg(1) != "" {
			return "baijiahao", seg(1), true
		}
	case host == "baijiahao.baidu.com":
		if seg(0) == "u" {
			if id := u.Query().Get("app_id"); id != "" {
				return "baijiahao", id, true
			}
		}
	}
	return "", "", false
}

var removalURLLikeRe = regexp.MustCompile(`(?i)https?://|\.(com|cn|tv)/`)

// NormalizeRemovalTarget 对位 TS normalizeRemovalTarget。
func NormalizeRemovalTarget(platform, rawHandle string) (string, string) {
	raw := strings.TrimSpace(rawHandle)
	if removalURLLikeRe.MatchString(raw) {
		if p, h, ok := ParseCompetitorURL(raw); ok {
			return p, CanonicalRemovalHandle(p, h)
		}
	}
	return platform, CanonicalRemovalHandle(platform, raw)
}

// CanonicalRemovalSite 对位 TS canonicalRemovalSite（与 canonicalHost 同口径）。
func CanonicalRemovalSite(raw string) string {
	return canonicalHost(raw)
}

// ── PG 实现 ──

func (p *Postgres) RemovalPendingExists(ctx context.Context, row RemovalRequestRow) (bool, error) {
	var n int
	q := `SELECT count(*) FROM "DataRemovalRequest" WHERE platform=$1 AND handle=$2 AND contact=$3 AND status='pending' AND kind=$4`
	args := []any{row.Platform, row.Handle, row.Contact, row.Kind}
	if row.Kind == RemovalKindComment {
		q += ` AND "commentText"=$5`
		args = append(args, row.CommentText)
	}
	if err := p.Pool.QueryRow(ctx, q, args...).Scan(&n); err != nil {
		return false, err
	}
	return n > 0, nil
}

func (p *Postgres) CreateRemovalRequest(ctx context.Context, row RemovalRequestRow) error {
	var reason, comment any
	if row.Reason != "" {
		reason = row.Reason
	}
	if row.Kind == RemovalKindComment {
		comment = row.CommentText
	}
	_, err := p.Pool.Exec(ctx, `INSERT INTO "DataRemovalRequest" (id, platform, handle, contact, reason, kind, "commentText", status) VALUES ($1,$2,$3,$4,$5,$6,$7,'pending')`,
		newCUIDish(), row.Platform, row.Handle, row.Contact, reason, row.Kind, comment)
	return err
}

// ── Memory 实现 ──

func (m *Memory) RemovalPendingExists(_ context.Context, row RemovalRequestRow) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, r := range m.removals {
		if r.Platform == row.Platform && r.Handle == row.Handle && r.Contact == row.Contact && r.Kind == row.Kind {
			if row.Kind != RemovalKindComment || r.CommentText == row.CommentText {
				return true, nil
			}
		}
	}
	return false, nil
}

func (m *Memory) CreateRemovalRequest(_ context.Context, row RemovalRequestRow) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.removals = append(m.removals, row)
	return nil
}
