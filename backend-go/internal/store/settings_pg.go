package store

import (
	"context"
	"time"
)

func (p *Postgres) GetAutomation(ctx context.Context, ws string) (string, error) {
	var cfg string
	err := p.Pool.QueryRow(ctx, `SELECT COALESCE("automationConfig",'{}') FROM "Workspace" WHERE id=$1`, ws).Scan(&cfg)
	return cfg, err
}
func (p *Postgres) SetAutomation(ctx context.Context, ws, cfg string) error {
	_, err := p.Pool.Exec(ctx, `UPDATE "Workspace" SET "automationConfig"=$2 WHERE id=$1`, ws, cfg)
	return err
}
func (p *Postgres) MemberPassword(ctx context.Context, memberID string) (*string, bool, error) {
	var h *string
	err := p.Pool.QueryRow(ctx, `SELECT "passwordHash" FROM "Member" WHERE id=$1`, memberID).Scan(&h)
	if err != nil {
		return nil, false, nil
	}
	return h, true, nil
}
func (p *Postgres) SetMemberPassword(ctx context.Context, memberID, hash string) error {
	_, err := p.Pool.Exec(ctx, `UPDATE "Member" SET "passwordHash"=$2 WHERE id=$1`, memberID, hash)
	return err
}

const keysProviderCols = `id,"tenantId",label,vendor,"baseUrl",model,region,COALESCE(routing,'{}'),COALESCE(status,'untested'),"isDefault"`

func (p *Postgres) ProvidersList(ctx context.Context, tenantID string) ([]KeysProvider, error) {
	rows, err := p.Pool.Query(ctx, `SELECT `+keysProviderCols+` FROM "ModelProvider" WHERE "tenantId"=$1 ORDER BY "createdAt" ASC`, tenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []KeysProvider{}
	for rows.Next() {
		var r KeysProvider
		if err := rows.Scan(&r.ID, &r.TenantID, &r.Label, &r.Vendor, &r.BaseURL, &r.Model, &r.Region, &r.Routing, &r.Status, &r.IsDefault); err == nil {
			out = append(out, r)
		}
	}
	return out, nil
}
func (p *Postgres) ProvidersForLLM(ctx context.Context, tenantID string) ([]KeysProvider, error) {
	rows, err := p.Pool.Query(ctx, `SELECT `+keysProviderCols+`,"apiKeyEnc" FROM "ModelProvider" WHERE "tenantId"=$1 AND COALESCE(status,'')<>'failed' ORDER BY "createdAt" ASC`, tenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []KeysProvider{}
	for rows.Next() {
		var r KeysProvider
		if err := rows.Scan(&r.ID, &r.TenantID, &r.Label, &r.Vendor, &r.BaseURL, &r.Model, &r.Region, &r.Routing, &r.Status, &r.IsDefault, &r.APIKeyEnc); err == nil {
			out = append(out, r)
		}
	}
	return out, nil
}
func (p *Postgres) ProviderCreate(ctx context.Context, rec KeysProvider) (string, error) {
	id := newCUIDish()
	_, err := p.Pool.Exec(ctx, `INSERT INTO "ModelProvider"(id,"tenantId",label,vendor,"baseUrl","apiKeyEnc",model,region,status,"isDefault") VALUES($1,$2,$3,$4,$5,$6,$7,$8,'untested',$9)`,
		id, rec.TenantID, rec.Label, rec.Vendor, rec.BaseURL, rec.APIKeyEnc, rec.Model, rec.Region, rec.IsDefault)
	return id, err
}
func (p *Postgres) ProviderDelete(ctx context.Context, tenantID, id string) error {
	_, err := p.Pool.Exec(ctx, `DELETE FROM "ModelProvider" WHERE id=$1 AND "tenantId"=$2`, id, tenantID)
	return err
}
func (p *Postgres) ProviderSetDefault(ctx context.Context, tenantID, id string) error {
	if _, err := p.Pool.Exec(ctx, `UPDATE "ModelProvider" SET "isDefault"=false WHERE "tenantId"=$1`, tenantID); err != nil {
		return err
	}
	_, err := p.Pool.Exec(ctx, `UPDATE "ModelProvider" SET "isDefault"=true WHERE id=$1 AND "tenantId"=$2`, id, tenantID)
	return err
}
func (p *Postgres) ProviderSetRouting(ctx context.Context, id, routing string) error {
	_, err := p.Pool.Exec(ctx, `UPDATE "ModelProvider" SET routing=$2 WHERE id=$1`, id, routing)
	return err
}

func (p *Postgres) PublishCredGet(ctx context.Context, accountID, platform string) (*PublishCred, error) {
	var c PublishCred
	err := p.Pool.QueryRow(ctx, `SELECT id,"accountId",platform,"appId",COALESCE(status,'untested'),"tokenEnc","externalUid","tokenExpiresAt" FROM "PublishCredential" WHERE "accountId"=$1 AND platform=$2`, accountID, platform).Scan(&c.ID, &c.AccountID, &c.Platform, &c.AppID, &c.Status, &c.TokenEnc, &c.ExternalUID, &c.TokenExpiresAt)
	if err != nil {
		return nil, nil
	}
	return &c, nil
}
func (p *Postgres) PublishCredUpsert(ctx context.Context, accountID, platform, appID, secretEnc string, linkURL *string) error {
	_, err := p.Pool.Exec(ctx, `INSERT INTO "PublishCredential"(id,"accountId",platform,"appId","appSecretEnc",status,"linkUrl") VALUES($1,$2,$3,$4,$5,'untested',$6)
		ON CONFLICT ("accountId",platform) DO UPDATE SET "appId"=$4,"appSecretEnc"=$5,status='untested',"lastError"=NULL,"linkUrl"=$6,"tokenEnc"=NULL,"tokenExpiresAt"=NULL,"externalUid"=NULL`,
		newCUIDish(), accountID, platform, appID, secretEnc, linkURL)
	return err
}
func (p *Postgres) PublishCredDelete(ctx context.Context, accountID, platform string) error {
	_, err := p.Pool.Exec(ctx, `DELETE FROM "PublishCredential" WHERE "accountId"=$1 AND platform=$2`, accountID, platform)
	return err
}

const botCols = `id,"workspaceId",provider,COALESCE(label,''),COALESCE("pushEvents",'[]'),COALESCE("pushSchedule",'09:00'),COALESCE("allowCommands",'[]'),COALESCE("secretsEnc",''),"webhookUrl","inboundKey","agentTemplateId",enabled`

func (p *Postgres) scanBot(ctx context.Context, q string, args ...any) (*BotRec, error) {
	var b BotRec
	err := p.Pool.QueryRow(ctx, q, args...).Scan(&b.ID, &b.WorkspaceID, &b.Provider, &b.Label, &b.PushEvents, &b.PushSchedule, &b.AllowCommands, &b.SecretsEnc, &b.WebhookURL, &b.InboundKey, &b.AgentTemplateID, &b.Enabled)
	if err != nil {
		return nil, nil
	}
	return &b, nil
}
func (p *Postgres) BotGet(ctx context.Context, ws, id string) (*BotRec, error) {
	return p.scanBot(ctx, `SELECT `+botCols+` FROM "BotIntegration" WHERE id=$1 AND "workspaceId"=$2`, id, ws)
}
func (p *Postgres) BotByInboundKey(ctx context.Context, key string) (*BotRec, error) {
	return p.scanBot(ctx, `SELECT `+botCols+` FROM "BotIntegration" WHERE "inboundKey"=$1`, key)
}
func (p *Postgres) BotCreate(ctx context.Context, rec BotRec) (string, error) {
	id := newCUIDish()
	_, err := p.Pool.Exec(ctx, `INSERT INTO "BotIntegration"(id,"workspaceId",provider,label,"webhookUrl","inboundKey","secretsEnc","pushEvents","pushSchedule","allowCommands","agentTemplateId",enabled) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,true)`,
		id, rec.WorkspaceID, rec.Provider, rec.Label, rec.WebhookURL, rec.InboundKey, rec.SecretsEnc, rec.PushEvents, rec.PushSchedule, rec.AllowCommands, rec.AgentTemplateID)
	return id, err
}
func (p *Postgres) BotUpdate(ctx context.Context, id string, rec BotRec) error {
	_, err := p.Pool.Exec(ctx, `UPDATE "BotIntegration" SET provider=$2,label=$3,"webhookUrl"=$4,"inboundKey"=$5,"secretsEnc"=$6,"pushEvents"=$7,"pushSchedule"=$8,"allowCommands"=$9,"agentTemplateId"=$10,"updatedAt"=now() WHERE id=$1`,
		id, rec.Provider, rec.Label, rec.WebhookURL, rec.InboundKey, rec.SecretsEnc, rec.PushEvents, rec.PushSchedule, rec.AllowCommands, rec.AgentTemplateID)
	return err
}
func (p *Postgres) BotToggle(ctx context.Context, ws, id string, enabled bool) error {
	_, err := p.Pool.Exec(ctx, `UPDATE "BotIntegration" SET enabled=$3 WHERE id=$1 AND "workspaceId"=$2`, id, ws, enabled)
	return err
}
func (p *Postgres) BotDelete(ctx context.Context, ws, id string) error {
	_, err := p.Pool.Exec(ctx, `DELETE FROM "BotIntegration" WHERE id=$1 AND "workspaceId"=$2`, id, ws)
	return err
}
func (p *Postgres) BotSetAgent(ctx context.Context, ws, id string, templateID *string) (bool, error) {
	tag, err := p.Pool.Exec(ctx, `UPDATE "BotIntegration" SET "agentTemplateId"=$3 WHERE id=$1 AND "workspaceId"=$2`, id, ws, templateID)
	return tag.RowsAffected() > 0, err
}

func (p *Postgres) ShellSave(ctx context.Context, ws string, enabled bool, allowJSON string, root *string, mode string, timeoutSec int, cdp *string) error {
	_, err := p.Pool.Exec(ctx, `UPDATE "Workspace" SET "shellEnabled"=$2,"shellAllow"=$3,"shellRoot"=$4,"shellExecMode"=$5,"shellTimeoutSec"=$6,"browserCdpUrl"=$7 WHERE id=$1`, ws, enabled, allowJSON, root, mode, timeoutSec, cdp)
	return err
}
func (p *Postgres) SetBrowserCdp(ctx context.Context, ws string, cdp *string) error {
	_, err := p.Pool.Exec(ctx, `UPDATE "Workspace" SET "browserCdpUrl"=$2 WHERE id=$1`, ws, cdp)
	return err
}

func (p *Postgres) IngestFindReusable(ctx context.Context, ws, memberID, label string) (*IngestTok, error) {
	var t IngestTok
	err := p.Pool.QueryRow(ctx, `SELECT id,"workspaceId",label,token,"memberId","createdAt" FROM "IngestToken" WHERE "workspaceId"=$1 AND "memberId"=$2 AND label=$3 AND "revokedAt" IS NULL ORDER BY "createdAt" DESC LIMIT 1`, ws, memberID, label).Scan(&t.ID, &t.WorkspaceID, &t.Label, &t.Token, &t.MemberID, &t.CreatedAt)
	if err != nil {
		return nil, nil
	}
	return &t, nil
}
func (p *Postgres) IngestCreate(ctx context.Context, rec IngestTok) (string, error) {
	id := newCUIDish()
	_, err := p.Pool.Exec(ctx, `INSERT INTO "IngestToken"(id,"workspaceId",token,"tokenHash",label,"memberId","lastUsedAt") VALUES($1,$2,$3,$4,$5,$6,now())`, id, rec.WorkspaceID, rec.Token, rec.TokenHash, rec.Label, rec.MemberID)
	return id, err
}
func (p *Postgres) IngestCapRevoke(ctx context.Context, ws string, keep int, note string) error {
	_, err := p.Pool.Exec(ctx, `UPDATE "IngestToken" SET "revokedAt"=now(),"revokedNote"=$3 WHERE "workspaceId"=$1 AND "revokedAt" IS NULL AND id NOT IN (SELECT id FROM "IngestToken" WHERE "workspaceId"=$1 AND "revokedAt" IS NULL ORDER BY "createdAt" DESC LIMIT $2)`, ws, keep, note)
	return err
}
func (p *Postgres) IngestRevoke(ctx context.Context, ws, id, note string) (bool, error) {
	tag, err := p.Pool.Exec(ctx, `UPDATE "IngestToken" SET "revokedAt"=now(),"revokedNote"=$3 WHERE id=$1 AND "workspaceId"=$2 AND "revokedAt" IS NULL`, id, ws, note)
	return tag.RowsAffected() > 0, err
}
func (p *Postgres) IngestRevokeAll(ctx context.Context, ws, note string) (int, error) {
	tag, err := p.Pool.Exec(ctx, `UPDATE "IngestToken" SET "revokedAt"=now(),"revokedNote"=$2 WHERE "workspaceId"=$1 AND "revokedAt" IS NULL`, ws, note)
	return int(tag.RowsAffected()), err
}
func (p *Postgres) ClearWorkspaceIngestToken(ctx context.Context, ws string) error {
	_, err := p.Pool.Exec(ctx, `UPDATE "Workspace" SET "ingestToken"=NULL WHERE id=$1`, ws)
	return err
}

func (p *Postgres) MemberByPhone(ctx context.Context, phone string) (string, bool, error) {
	var id string
	err := p.Pool.QueryRow(ctx, `SELECT id FROM "Member" WHERE phone=$1`, phone).Scan(&id)
	if err != nil {
		return "", false, nil
	}
	return id, true, nil
}
func (p *Postgres) MemberLoginWays(ctx context.Context, memberID string) (*string, *string, bool, error) {
	var phone, wechat *string
	err := p.Pool.QueryRow(ctx, `SELECT phone,"wechatOpenId" FROM "Member" WHERE id=$1`, memberID).Scan(&phone, &wechat)
	if err != nil {
		return nil, nil, false, nil
	}
	return phone, wechat, true, nil
}
func (p *Postgres) SetMemberPhone(ctx context.Context, memberID string, phone *string) error {
	_, err := p.Pool.Exec(ctx, `UPDATE "Member" SET phone=$2 WHERE id=$1`, memberID, phone)
	return err
}
func (p *Postgres) SetMemberWechat(ctx context.Context, memberID string, openID *string) error {
	_, err := p.Pool.Exec(ctx, `UPDATE "Member" SET "wechatOpenId"=$2 WHERE id=$1`, memberID, openID)
	return err
}

func (p *Postgres) LatestCode(ctx context.Context, phone string) (*CodeRec, error) {
	var c CodeRec
	err := p.Pool.QueryRow(ctx, `SELECT id,code,attempts FROM "VerificationCode" WHERE phone=$1 AND consumed=false AND "expiresAt">now() ORDER BY "createdAt" DESC LIMIT 1`, phone).Scan(&c.ID, &c.Code, &c.Attempts)
	if err != nil {
		return nil, nil
	}
	return &c, nil
}
func (p *Postgres) ClaimCodeAttempt(ctx context.Context, id string, maxAttempts int) (bool, error) {
	tag, err := p.Pool.Exec(ctx, `UPDATE "VerificationCode" SET attempts=attempts+1 WHERE id=$1 AND consumed=false AND attempts<$2`, id, maxAttempts)
	return tag.RowsAffected() > 0, err
}
func (p *Postgres) ConsumeCode(ctx context.Context, id string) (bool, error) {
	tag, err := p.Pool.Exec(ctx, `UPDATE "VerificationCode" SET consumed=true WHERE id=$1 AND consumed=false`, id)
	return tag.RowsAffected() > 0, err
}
func (p *Postgres) CreateCode(ctx context.Context, phone, code, purpose string, expires time.Time) error {
	_, err := p.Pool.Exec(ctx, `INSERT INTO "VerificationCode"(id,phone,code,purpose,"expiresAt") VALUES($1,$2,$3,$4,$5)`, newCUIDish(), phone, code, purpose, expires)
	return err
}

// ProviderSetAPIKeyEnc 回写渠道行密钥信封（ChatGPT 订阅令牌刷新后续期落库，轮20-3）。
func (p *Postgres) ProviderSetAPIKeyEnc(ctx context.Context, id, apiKeyEnc string) error {
	_, err := p.Pool.Exec(ctx, `UPDATE "ModelProvider" SET "apiKeyEnc"=$2 WHERE id=$1`, id, apiKeyEnc)
	return err
}
