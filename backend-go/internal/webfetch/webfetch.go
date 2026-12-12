// Package webfetch 是带 SSRF 护栏的网页抓取（对位 TS lib/web/fetch.ts + ssrf.ts + robots.ts）。
//
// 铁律（与 TS 同口径，不写第二份判据）：
//   - 只许 http/https；localhost/.local/.internal/.localhost 与解析到内网的域名一律拒；
//   - DNS 解析后逐 IP 验私网段，TCP 连接锁定在已验证 IP 上（消除 rebinding TOCTOU）；
//   - 重定向手动逐跳复验（最多 3 跳）；超时 10s；体积上限 2MB；
//   - 默认遵守 robots.txt（BeaconBot token，最长匹配、Allow 优先），显式关掉才绕过。
package webfetch

import (
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	FetchTimeout = 10 * time.Second
	MaxBytes     = 2_000_000
	MaxRedirects = 3
	UserAgent    = "BeaconBot/1.0 (+https://beacon.iyunci.cn)"
	uaToken      = "beaconbot"
)

// ResolveAll 可注入（合成测试用假解析验证「域名解析到内网必拒」，不碰真 DNS）。
var ResolveAll = func(ctx context.Context, host string) ([]net.IP, error) {
	return net.DefaultResolver.LookupIP(ctx, "ip", host)
}

var privateCIDRs []*net.IPNet

func init() {
	for _, c := range []string{
		"10.0.0.0/8", "127.0.0.0/8", "169.254.0.0/16", "192.168.0.0/16",
		"172.16.0.0/12", "0.0.0.0/8", "100.64.0.0/10", "192.0.2.0/24", "198.51.100.0/24", "203.0.113.0/24",
		"::1/128", "::/128", "fe80::/10", "fc00::/7",
	} {
		_, n, err := net.ParseCIDR(c)
		if err == nil {
			privateCIDRs = append(privateCIDRs, n)
		}
	}
}

// IsPrivateIP 对位 TS isPrivateIp（含 IPv4-mapped IPv6 还原）。
func IsPrivateIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	if v4 := ip.To4(); v4 != nil {
		ip = v4
	}
	for _, n := range privateCIDRs {
		if n.Contains(ip) {
			return true
		}
	}
	return false
}

// AssertPublicURL 校验并解析（对位 assertPublicUrl）：返回归一 URL 与已验证 IP 列表。
func AssertPublicURL(ctx context.Context, raw string) (*url.URL, []net.IP, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme == "" || u.Host == "" {
		return nil, nil, fmt.Errorf("网址格式不合法")
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, nil, fmt.Errorf("只支持 http/https 链接")
	}
	host := strings.ToLower(u.Hostname())
	if host == "localhost" || strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".internal") || strings.HasSuffix(host, ".localhost") {
		return nil, nil, fmt.Errorf("不允许访问内网 / 本机地址")
	}
	if ip := net.ParseIP(host); ip != nil {
		if IsPrivateIP(ip) {
			return nil, nil, fmt.Errorf("不允许访问内网 / 本机地址")
		}
		return u, []net.IP{ip}, nil
	}
	addrs, err := ResolveAll(ctx, host)
	if err != nil || len(addrs) == 0 {
		return nil, nil, fmt.Errorf("无法解析该网址的域名")
	}
	for _, a := range addrs {
		if IsPrivateIP(a) {
			return nil, nil, fmt.Errorf("不允许访问内网 / 本机地址")
		}
	}
	return u, addrs, nil
}

// normalizeGithub 对位 normalizeGithubUrl（blob → raw）。
func normalizeGithub(u *url.URL) *url.URL {
	if u.Hostname() != "github.com" {
		return u
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(parts) >= 4 && parts[2] == "blob" {
		nu := &url.URL{Scheme: "https", Host: "raw.githubusercontent.com",
			Path: "/" + parts[0] + "/" + parts[1] + "/" + strings.Join(parts[3:], "/")}
		return nu
	}
	return u
}

type FetchedPage struct {
	FinalURL    *url.URL
	ContentType string
	Text        string
}

// pinnedClient 构造把连接锁定在已验证 IP 上的 client（防 rebinding）。
func pinnedClient(ips []net.IP, target *url.URL) *http.Client {
	dialer := &net.Dialer{Timeout: 5 * time.Second}
	transport := &http.Transport{
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			_, port, err := net.SplitHostPort(addr)
			if err != nil {
				port = "443"
				if target.Scheme == "http" {
					port = "80"
				}
			}
			var lastErr error
			for _, ip := range ips {
				conn, derr := dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
				if derr == nil {
					return conn, nil
				}
				lastErr = derr
			}
			return nil, lastErr
		},
		TLSClientConfig: &tls.Config{ServerName: target.Hostname(), MinVersion: tls.VersionTLS12},
	}
	return &http.Client{
		Timeout:   FetchTimeout,
		Transport: transport,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

// SafeFetch 对位 TS safeFetch：逐跳 SSRF 复验 + robots（默认遵守）。
func SafeFetch(ctx context.Context, startURL string, respectRobots bool) (*FetchedPage, error) {
	if parsed, perr := url.Parse(strings.TrimSpace(startURL)); perr == nil {
		startURL = normalizeGithub(parsed).String()
	}
	current, ips, err := AssertPublicURL(ctx, startURL)
	if err != nil {
		return nil, err
	}
	for hop := 0; hop <= MaxRedirects; hop++ {
		if respectRobots {
			allowed, reason, rerr := CheckRobots(ctx, current)
			if rerr == nil && !allowed {
				return nil, fmt.Errorf("抓取被拒绝：%s", reason)
			}
		}
		cli := pinnedClient(ips, current)
		closeTransport := func() {
			if tr, ok := cli.Transport.(*http.Transport); ok {
				tr.CloseIdleConnections()
			}
		}
		req, rerr := http.NewRequestWithContext(ctx, http.MethodGet, current.String(), nil)
		if rerr != nil {
			closeTransport()
			return nil, rerr
		}
		req.Header.Set("User-Agent", UserAgent)
		req.Header.Set("Accept", "text/html,application/json,text/markdown,text/plain,*/*")
		resp, ferr := cli.Do(req)
		if ferr != nil {
			closeTransport()
			if ctx.Err() != nil {
				return nil, fmt.Errorf("抓取失败：请求超时")
			}
			return nil, fmt.Errorf("抓取失败：%v", ferr)
		}
		if resp.StatusCode >= 300 && resp.StatusCode < 400 {
			loc := resp.Header.Get("Location")
			resp.Body.Close()
			closeTransport()
			if loc == "" {
				return nil, fmt.Errorf("抓取失败：HTTP %d 但无跳转地址", resp.StatusCode)
			}
			if hop == MaxRedirects {
				return nil, fmt.Errorf("重定向次数过多")
			}
			next, nerr := current.Parse(loc)
			if nerr != nil {
				return nil, fmt.Errorf("抓取失败：跳转地址不合法")
			}
			next = normalizeGithub(next)
			nu, nips, verr := AssertPublicURL(ctx, next.String())
			if verr != nil {
				return nil, verr
			}
			ips = nips
			current = nu
			continue
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			resp.Body.Close()
			closeTransport()
			return nil, fmt.Errorf("抓取失败：HTTP %d", resp.StatusCode)
		}
		ct := resp.Header.Get("Content-Type")
		buf, rerr := io.ReadAll(io.LimitReader(resp.Body, MaxBytes+1))
		resp.Body.Close()
		closeTransport()
		if rerr != nil {
			return nil, fmt.Errorf("抓取失败：%v", rerr)
		}
		if len(buf) > MaxBytes {
			return nil, fmt.Errorf("目标内容过大（>2MB）")
		}
		return &FetchedPage{FinalURL: current, ContentType: ct, Text: decodeBuffer(buf, ct)}, nil
	}
	return nil, fmt.Errorf("重定向次数过多")
}

func decodeBuffer(buf []byte, contentType string) string {
	// Go 侧只做 UTF-8 直通（无效字节替换）；GB18030 等老编码在 TS 侧有兜底，
	// Go 侧如实局限：提取层对乱码正文会因字数/墙规则兜底，不假装解码成功。
	if utf8.Valid(buf) {
		return string(buf)
	}
	return strings.ToValidUTF8(string(buf), "�")
}

// ── robots（对位 lib/web/robots.ts：分组解析、最长匹配 Allow 优先）──

type robotsRule struct {
	allow   bool
	pattern string
}

type robotsGroup struct {
	agents []string
	rules  []robotsRule
}

var robotsCache = struct {
	sync.Mutex
	m map[string][]robotsGroup
}{m: map[string][]robotsGroup{}}

func parseRobots(body string) []robotsGroup {
	var groups []robotsGroup
	var cur *robotsGroup
	started := false
	flush := func() {
		if cur != nil && len(cur.agents) > 0 {
			groups = append(groups, *cur)
		}
		cur = nil
		started = false
	}
	for _, line := range strings.Split(body, "\n") {
		if i := strings.Index(line, "#"); i >= 0 {
			line = line[:i]
		}
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		key, val, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		key = strings.ToLower(strings.TrimSpace(key))
		val = strings.TrimSpace(val)
		switch key {
		case "user-agent":
			if cur == nil || started {
				flush()
				cur = &robotsGroup{}
			}
			cur.agents = append(cur.agents, strings.ToLower(val))
		case "allow", "disallow":
			if cur == nil {
				cur = &robotsGroup{}
			}
			started = true
			if val == "" {
				continue // Disallow:（空）= 不禁止任何东西
			}
			cur.rules = append(cur.rules, robotsRule{allow: key == "allow", pattern: val})
		}
	}
	flush()
	return groups
}

func robotsPatternMatch(pattern, path string) bool {
	anchor := strings.HasSuffix(pattern, "$")
	if anchor {
		pattern = strings.TrimSuffix(pattern, "$")
	}
	parts := strings.Split(pattern, "*")
	if len(parts) == 1 {
		if anchor {
			return path == pattern
		}
		return strings.HasPrefix(path, pattern)
	}
	if !strings.HasPrefix(path, parts[0]) {
		return false
	}
	rest := path[len(parts[0]):]
	for i, p := range parts[1:] {
		if p == "" {
			continue
		}
		idx := strings.Index(rest, p)
		if idx < 0 {
			return false
		}
		if anchor && i == len(parts)-2 {
			return strings.HasSuffix(rest, p)
		}
		rest = rest[idx+len(p):]
	}
	return true
}

// pathAllowed 对位 isPathAllowed：最长匹配优先，同长 Allow 胜。
func pathAllowed(groups []robotsGroup, path string) bool {
	bestLen := -1
	allowed := true
	for _, g := range groups {
		for _, r := range g.rules {
			if robotsPatternMatch(r.pattern, path) {
				l := len(strings.TrimSuffix(r.pattern, "$"))
				if l > bestLen || (l == bestLen && r.allow) {
					bestLen = l
					allowed = r.allow
				}
			}
		}
	}
	return allowed
}

func selectGroups(groups []robotsGroup) []robotsGroup {
	for _, g := range groups {
		for _, a := range g.agents {
			if a == uaToken {
				return []robotsGroup{g}
			}
		}
	}
	var out []robotsGroup
	for _, g := range groups {
		for _, a := range g.agents {
			if a == "*" {
				out = append(out, g)
			}
		}
	}
	return out
}

// CheckRobots 读 robots.txt 判定（读不到 robots 视为允许，与 TS loadRobots 兜底一致：抓取失败不拦正文）。
func CheckRobots(ctx context.Context, u *url.URL) (bool, string, error) {
	origin := u.Scheme + "://" + u.Host
	robotsCache.Lock()
	groups, cached := robotsCache.m[origin]
	robotsCache.Unlock()
	if !cached {
		ru, ips, err := AssertPublicURL(ctx, origin+"/robots.txt")
		if err != nil {
			return true, "", nil
		}
		cli := pinnedClient(ips, ru)
		closeRobotsTransport := func() {
			if tr, ok := cli.Transport.(*http.Transport); ok {
				tr.CloseIdleConnections()
			}
		}
		req, rerr := http.NewRequestWithContext(ctx, http.MethodGet, ru.String(), nil)
		if rerr != nil {
			closeRobotsTransport()
			return true, "", nil
		}
		req.Header.Set("User-Agent", UserAgent)
		resp, ferr := cli.Do(req)
		if ferr != nil {
			closeRobotsTransport()
			return true, "", nil
		}
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512<<10))
		resp.Body.Close()
		closeRobotsTransport()
		if resp.StatusCode == 200 {
			groups = parseRobots(string(body))
		} else {
			groups = nil
		}
		robotsCache.Lock()
		if len(robotsCache.m) >= 2048 {
			robotsCache.m = map[string][]robotsGroup{}
		}
		robotsCache.m[origin] = groups
		robotsCache.Unlock()
	}
	sel := selectGroups(groups)
	target := u.EscapedPath()
	if target == "" {
		target = "/"
	}
	if u.RawQuery != "" {
		target += "?" + u.RawQuery
	}
	if pathAllowed(sel, target) {
		return true, "", nil
	}
	return false, fmt.Sprintf("%s 的 robots.txt 不允许抓取 %s", u.Hostname(), u.Path), nil
}
