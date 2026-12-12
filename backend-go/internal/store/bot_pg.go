package store

import (
	"context"
	"encoding/json"
	"iyunci.cn/beacon/internal/bot"
	"iyunci.cn/beacon/internal/secrets"
)

// LookupIntegration 按 inboundKey 反查并解密 secretsEnc（与 TS readBotSecrets 对齐：
// AES-256-GCM、key=SHA256(BEACON_MASTER_KEY)，格式 iv.tag.data）。只取入站验签需要的三项，
// 其余 bot secrets 不进本结构、更不回显。解密失败置 SecretsUnreadable，handler 须 fail-closed。
func (p *Postgres) LookupIntegration(key, provider string) (*bot.Integration, error) {
	var it bot.Integration
	var secretsEnc string
	var allowJSON string
	err := p.Pool.QueryRow(context.Background(), `SELECT id,"workspaceId",provider,enabled,COALESCE("secretsEnc",''),COALESCE("allowCommands",'[]'),COALESCE("agentTemplateId",'') FROM "BotIntegration" WHERE "inboundKey"=$1`, key).Scan(&it.ID, &it.WorkspaceID, &it.Provider, &it.Enabled, &secretsEnc, &allowJSON, &it.AgentTemplateID)
	_ = json.Unmarshal([]byte(allowJSON), &it.AllowCommands)
	if err != nil || it.Provider != provider {
		return nil, nil
	}
	if secretsEnc != "" {
		plain, derr := secrets.Decrypt(secretsEnc, p.MasterKey, p.Prod)
		if derr != nil {
			it.SecretsUnreadable = true
			return &it, nil
		}
		var s struct {
			VerificationToken string `json:"verificationToken"`
			EncryptKey        string `json:"encryptKey"`
			AppSecret         string `json:"appSecret"`
		}
		if jerr := json.Unmarshal([]byte(plain), &s); jerr != nil {
			it.SecretsUnreadable = true
			return &it, nil
		}
		it.VerificationToken, it.EncryptKey, it.AppSecret = s.VerificationToken, s.EncryptKey, s.AppSecret
	}
	return &it, nil
}
func (m *Memory) LookupIntegration(key, provider string) (*bot.Integration, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.Bots == nil {
		return nil, nil
	}
	if it, ok := m.Bots[key+"/"+provider]; ok {
		c := it
		return &c, nil
	}
	return nil, nil
}
