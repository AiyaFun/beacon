package llm

import "testing"

// 轮20-3 纯逻辑：信封解析与刷新判定（假令牌，不碰真实订阅）。
func TestChatGPTSecretAndRefreshLogic(t *testing.T) {
	if _, err := ParseChatGPTSecret(`{"v":1,"tokens":{"access":"a","refresh":"r","accountId":"acct"}}`); err != nil {
		t.Fatalf("合法信封应解析: %v", err)
	}
	if _, err := ParseChatGPTSecret(`{"v":2,"tokens":{"access":"a","refresh":"r","accountId":"acct"}}`); err == nil {
		t.Fatalf("版本不对应拒")
	}
	if _, err := ParseChatGPTSecret(`{"v":1,"tokens":{"access":"a"}}`); err == nil {
		t.Fatalf("缺 refresh/accountId 应拒")
	}
	if _, err := ParseChatGPTSecret(`not json`); err == nil {
		t.Fatalf("坏 JSON 应拒")
	}
	now := int64(1_700_000_000_000)
	if !ChatGPTTokensNeedRefresh(ChatGPTTokens{ExpiresAt: now + 60_000}, now) {
		t.Fatalf("到期前 5 分钟内应刷新")
	}
	if ChatGPTTokensNeedRefresh(ChatGPTTokens{ExpiresAt: now + 3_600_000}, now) {
		t.Fatalf("到期还早不应刷新")
	}
	if !ChatGPTTokensNeedRefresh(ChatGPTTokens{LastRefresh: now - 9*24*3_600_000}, now) {
		t.Fatalf("未知到期且 8 天未刷应刷新")
	}
}
