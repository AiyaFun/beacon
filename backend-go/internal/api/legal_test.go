package api

import (
	"context"
	"testing"

	"iyunci.cn/beacon/internal/store"
)

func TestRemovalNormalize(t *testing.T) {
	// X 链接归一：去 @ 转小写
	p, h := store.NormalizeRemovalTarget("x", "https://x.com/AiyaFun")
	if p != "x" || h != "aiyafun" {
		t.Fatalf("x normalize: %s %s", p, h)
	}
	// YouTube @ 保留并小写
	p, h = store.NormalizeRemovalTarget("youtube", "https://www.youtube.com/@SomeChannel")
	if p != "youtube" || h != "@somechannel" {
		t.Fatalf("yt normalize: %s %s", p, h)
	}
	// B站 mid
	p, h = store.NormalizeRemovalTarget("bilibili", "https://space.bilibili.com/123456")
	if p != "bilibili" || h != "123456" {
		t.Fatalf("bili normalize: %s %s", p, h)
	}
	// 手打 @X 标识
	_, h = store.NormalizeRemovalTarget("tiktok", "@FooBar")
	if h != "foobar" {
		t.Fatalf("tiktok handle: %s", h)
	}
	// 站点归一
	if got := store.CanonicalRemovalSite("https://www.Example.com/path"); got != "example.com" {
		t.Fatalf("site: %s", got)
	}
	// Memory 落库+去重
	mem := store.NewMemory()
	row := store.RemovalRequestRow{Platform: "x", Handle: "aiyafun", Contact: "a@b.com", Kind: "account"}
	if err := mem.CreateRemovalRequest(context.Background(), row); err != nil {
		t.Fatal(err)
	}
	exists, _ := mem.RemovalPendingExists(context.Background(), row)
	if !exists {
		t.Fatal("去重应命中")
	}
}
