package api

import (
	"iyunci.cn/beacon/internal/httpx"
	"net/http"
)

// stub 不是假装成功：明确 501 + code=not_migrated，让灰度/监控一眼看出未接管。鉴权类 stub 先验令牌再报 501，避免未迁接口变成无鉴权入口。
func notMigrated(w http.ResponseWriter, what string) {
	httpx.JSON(w, 501, map[string]any{"ok": false, "code": "not_migrated", "error": what + " 尚未迁到 Go（仍由 Next 处理）"})
}
