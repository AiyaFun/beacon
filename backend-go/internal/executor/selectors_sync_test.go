package executor

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestSelectorsMatchTSSource 以 TS lib/publish/selectors.ts 为唯一源对账：
// 本地有仓库文件时逐平台逐选择器比对；无文件（独立构建）时跳过。
func TestSelectorsMatchTSSource(t *testing.T) {
	path := filepath.Join("..", "..", "..", "lib", "publish", "selectors.ts")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Skip("无 TS 源文件，跳过对账")
	}
	src := string(raw)
	for platform, sel := range PublishSelectors {
		if !strings.Contains(src, sel.URL) {
			t.Errorf("%s URL 与 TS 不一致: %s", platform, sel.URL)
		}
		for _, s := range append(append([]string{}, sel.Title...), sel.Body...) {
			if !strings.Contains(src, "'"+s+"'") && !strings.Contains(src, "`"+s+"`") && !strings.Contains(src, `"`+s+`"`) {
				t.Errorf("%s 选择器在 TS 源中找不到: %s", platform, s)
			}
		}
	}
	// 平台集合一致性（TS 8 平台）
	for _, p := range []string{"douyin", "xiaohongshu", "bilibili", "shipinhao", "zhihu", "toutiao", "baijiahao", "kuaishou"} {
		if _, ok := PublishSelectors[p]; !ok {
			t.Errorf("缺平台 %s", p)
		}
	}
}
