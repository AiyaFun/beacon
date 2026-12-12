package webfetch

import (
	"context"
	"net"
	"net/url"
	"strings"
	"testing"
)

func TestAssertPublicURLRejectsPrivate(t *testing.T) {
	ctx := context.Background()
	for _, raw := range []string{
		"ftp://example.com/a", "http://127.0.0.1/admin", "http://10.0.0.5/",
		"http://192.168.1.1/", "http://172.16.0.9/", "http://[::1]/",
		"http://localhost:8080/", "http://foo.local/", "http://a.internal/",
		"http://169.254.169.254/latest/meta-data",
	} {
		if _, _, err := AssertPublicURL(ctx, raw); err == nil {
			t.Fatalf("应拒绝 %s", raw)
		}
	}
	// 域名解析到内网 → 拒（假解析器，不碰真 DNS）
	orig := ResolveAll
	defer func() { ResolveAll = orig }()
	ResolveAll = func(context.Context, string) ([]net.IP, error) {
		return []net.IP{net.ParseIP("10.1.2.3")}, nil
	}
	if _, _, err := AssertPublicURL(ctx, "https://evil.example.com/"); err == nil || !strings.Contains(err.Error(), "内网") {
		t.Fatalf("解析到内网应拒绝: %v", err)
	}
	ResolveAll = func(context.Context, string) ([]net.IP, error) {
		return []net.IP{net.ParseIP("93.184.216.34")}, nil
	}
	u, ips, err := AssertPublicURL(ctx, "https://example.com/a?b=1")
	if err != nil || u.Hostname() != "example.com" || len(ips) != 1 {
		t.Fatalf("公网应放行: %v %v", u, err)
	}
	if !IsPrivateIP(net.ParseIP("::ffff:127.0.0.1")) {
		t.Fatalf("IPv4-mapped 回环应判私网")
	}
}

func TestRobotsLongestMatch(t *testing.T) {
	groups := parseRobots("User-agent: *\nDisallow: /private\nAllow: /private/ok\n\nUser-agent: BeaconBot\nDisallow: /x\n")
	sel := selectGroups(groups)
	if sel[0].agents[0] != "beaconbot" {
		t.Fatalf("应优先 BeaconBot 组: %+v", sel)
	}
	if !pathAllowed(sel, "/private") {
		t.Fatalf("BeaconBot 组只有 /x 规则，/private 应允许")
	}
	if pathAllowed(sel, "/x/1") {
		t.Fatalf("/x 应被 Disallow")
	}
	// 回落到 * 组：最长匹配 Allow 胜
	star := parseRobots("User-agent: *\nDisallow: /private\nAllow: /private/ok\n")
	if pathAllowed(star, "/private/secret") || !pathAllowed(star, "/private/ok/page") {
		t.Fatalf("最长匹配口径错")
	}
	u, _ := url.Parse("https://example.com/x")
	if u == nil {
		t.Fatal("url")
	}
}
