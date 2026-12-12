package api

// ChatGPT 订阅看图组装（轮20-3）：对位 TS llmVision 的 ChatGPT 回落路。
// cover 档无 env 视觉渠道且形态允许（appliance/private）时，取租户 vendor=chatgpt 渠道行，
// 解密令牌信封 → llm.ChatGPTClient 走 Codex Responses（input_image）；用量按 byok 记账。
// 闸门不变：信封读不出如实报重新登录、调用失败如实失败，绝不降级假分析、绝不拿令牌冒充 Key。

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"iyunci.cn/beacon/internal/llm"
	"iyunci.cn/beacon/internal/secrets"
	"iyunci.cn/beacon/internal/store"
)

// chatgptCodexBaseOverride 供合成测试注入假 Codex 服务器（生产空 → llm.ChatGPTCodexBase）。
var chatgptCodexBaseOverride string

// chatgptVisionClient 组装订阅看图客户端；found=false 表示租户没有可用订阅渠道行。
func (a *App) chatgptVisionClient(ctx context.Context, sess *store.Session) (*llm.ChatGPTClient, bool, error) {
	ss, ok := a.Store.(interface {
		ProvidersForLLM(context.Context, string) ([]store.KeysProvider, error)
	})
	if !ok {
		return nil, false, nil
	}
	rows, err := ss.ProvidersForLLM(ctx, sess.TenantID)
	if err != nil {
		return nil, false, nil
	}
	var row *store.KeysProvider
	for i := range rows {
		if rows[i].Vendor == "chatgpt" && rows[i].Status != "failed" {
			row = &rows[i]
			break
		}
	}
	if row == nil {
		return nil, false, nil
	}
	plain, derr := secrets.Decrypt(row.APIKeyEnc, a.Cfg.MasterKey, a.Cfg.IsProd())
	if derr != nil {
		return nil, true, errors.New("ChatGPT 订阅登录态无法读取，请到「接入与密钥」重新登录")
	}
	secret, perr := llm.ParseChatGPTSecret(plain)
	if perr != nil {
		return nil, true, errors.New("ChatGPT 订阅登录态无法读取，请到「接入与密钥」重新登录")
	}
	client := &llm.ChatGPTClient{
		Model: row.Model, Effort: secret.Effort, Tokens: secret.Tokens,
		AuthBase: chatgptBase(), CodexBase: chatgptCodexBaseOverride,
	}
	// 刷新后续期回写：重新信封加密落回同一渠道行（失败不拖垮本次调用）。
	client.OnTokens = func(t llm.ChatGPTTokens) {
		up, ok := a.Store.(interface {
			ProviderSetAPIKeyEnc(context.Context, string, string) error
		})
		if !ok {
			return
		}
		env, merr := json.Marshal(llm.ChatGPTSecret{V: 1, Tokens: t, Effort: secret.Effort})
		if merr != nil {
			return
		}
		if enc, eerr := secrets.Encrypt(string(env), a.Cfg.MasterKey, a.Cfg.IsProd()); eerr == nil {
			_ = up.ProviderSetAPIKeyEnc(ctx, row.ID, enc)
		}
	}
	return client, true, nil
}

// recordChatgptVisionUsage 订阅看图按 byok 记账（TS llmVision source=byok 同口径；记账失败不拖垮结果）。
func (a *App) recordChatgptVisionUsage(ctx context.Context, sess *store.Session, res llm.Result) {
	ls, ok := a.Store.(store.LlmLogStore)
	if !ok {
		return
	}
	_ = ls.RecordLlmCall(ctx, store.LlmCallRow{
		TenantID: &sess.TenantID, Fn: "vision", Provider: res.Provider, Model: res.Model,
		PromptTokens: res.Usage.PromptTokens, CompletionTokens: res.Usage.CompletionTokens,
		Source: "byok", CreatedAt: time.Now(),
	})
}
