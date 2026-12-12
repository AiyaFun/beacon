package store

// 登录/首启向导/多账号管理/AI 爬虫落账数据面（纯 Go 彻底收口）：
// 对位 app/login/actions.ts、lib/auth.ts、app/setup/actions.ts、lib/setup/state.ts、
// app/(app)/actions.ts、lib/account/merge.ts、lib/geo/crawler-log.ts。

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

const (
	DemoMemberID  = "demo-member-fixed-0001"
	DemoAccountID = "demo-account-fixed-0001"
)

type InvitePreview struct {
	ID         string
	TenantID   string
	TenantName string
	Phone      *string
	Role       string
	Token      string
}

type PasswordCandidate struct {
	MemberID        string
	TenantID        string
	PasswordHash    string
	TenantStatus    string
	SuspendedReason *string
}

type SetupLLMInput struct {
	Vendor    string
	BaseURL   string
	Model     string
	APIKeyEnc string
}

type AccountInventoryRow struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	Count int    `json:"count"`
}

type MergeCountRow struct {
	Label string `json:"label"`
	Count int    `json:"count"`
}

type MergeResult struct {
	OK         bool            `json:"ok"`
	Error      string          `json:"error,omitempty"`
	SourceName string          `json:"sourceName,omitempty"`
	TargetName string          `json:"targetName,omitempty"`
	Moved      []MergeCountRow `json:"moved,omitempty"`
	Dropped    []MergeCountRow `json:"dropped,omitempty"`
}

type AuthLoginStore interface {
	RecentCodeExists(ctx context.Context, phone string, since time.Time) (bool, error)
	ResolveInvite(ctx context.Context, token string) (*InvitePreview, error)
	MemberByPhoneFull(ctx context.Context, phone string) (*MemberBinding, error)
	TenantSuspendedReason(ctx context.Context, tenantID string) (suspended bool, reason string, err error)
	AcceptTargetedInvite(ctx context.Context, inviteID, memberID, legalVersion string) error
	JoinPhoneByInvite(ctx context.Context, inviteID, tenantID, role, phone, legalVersion string) (*MemberBinding, error)
	ProvisionPhoneUser(ctx context.Context, phone, legalVersion string) (*MemberBinding, error)
	RecordMemberConsent(ctx context.Context, memberID, legalVersion string) error
	EnsureDemoTenant(ctx context.Context) error
	MembersByNameWithPassword(ctx context.Context, name string) ([]PasswordCandidate, error)

	IsSetupInitialized(ctx context.Context) (bool, error)
	CompleteSetup(ctx context.Context, adminName, passwordHash, orgName string, llm *SetupLLMInput) (memberID string, alreadyDone bool, err error)

	AccountExistsInWorkspace(ctx context.Context, workspaceID, accountID string) (bool, error)
	AccountCreate(ctx context.Context, workspaceID, name, platform string, handle *string) (string, error)
	AccountUpdate(ctx context.Context, workspaceID, accountID, name, platform string, handle *string) (bool, error)
	AccountArchive(ctx context.Context, workspaceID, accountID string) (errMsg string, err error)
	AccountRestore(ctx context.Context, workspaceID, accountID string) (bool, error)
	AccountInventory(ctx context.Context, workspaceID, accountID string) ([]AccountInventoryRow, bool, error)
	AccountMerge(ctx context.Context, workspaceID, sourceID, targetID string) (MergeResult, error)
	AccountDelete(ctx context.Context, workspaceID, accountID, confirmName string) (deletedName, errMsg string, err error)

	RecordCrawlerHit(ctx context.Context, agent, purpose, path, day string, now time.Time) error
}

var storePlatformNames = map[string]string{
	"douyin":       "抖音",
	"xiaohongshu":  "小红书",
	"bilibili":     "B站",
	"weibo":        "微博",
	"zhihu":        "知乎",
	"wechat":       "公众号",
	"channels":     "视频号",
	"kuaishou":     "快手",
	"toutiao":      "今日头条",
	"baijiahao":    "百家号",
	"penguin":      "企鹅号",
	"dayuhao":      "大鱼号",
	"dedao":        "得到",
	"x":            "X (Twitter)",
	"youtube":      "YouTube",
	"instagram":    "Instagram",
	"tiktok":       "TikTok",
	"linkedin":     "LinkedIn",
	"threads":      "Threads",
	"reddit":       "Reddit",
	"multi":        "多平台",
}

func storePlatformLabel(p string) string {
	if v, ok := storePlatformNames[p]; ok {
		return v
	}
	return p
}

// ── Postgres ──

func (p *Postgres) RecentCodeExists(ctx context.Context, phone string, since time.Time) (bool, error) {
	var id string
	err := p.Pool.QueryRow(ctx, `SELECT id FROM "VerificationCode" WHERE phone=$1 AND "createdAt">$2 LIMIT 1`, phone, since).Scan(&id)
	if err != nil {
		return false, nil
	}
	return true, nil
}

func (p *Postgres) ResolveInvite(ctx context.Context, token string) (*InvitePreview, error) {
	tok := strings.TrimSpace(token)
	if tok == "" {
		return nil, nil
	}
	var inv InvitePreview
	err := p.Pool.QueryRow(ctx, `SELECT i.id, i."tenantId", COALESCE(t.name,''), i.phone, COALESCE(i.role,'creator'), i.token
		FROM "Invite" i JOIN "Tenant" t ON t.id=i."tenantId"
		WHERE i.token=$1 AND i.status='pending' AND i."expiresAt">now() LIMIT 1`, tok).Scan(
		&inv.ID, &inv.TenantID, &inv.TenantName, &inv.Phone, &inv.Role, &inv.Token)
	if err != nil {
		return nil, nil
	}
	return &inv, nil
}

func (p *Postgres) MemberByPhoneFull(ctx context.Context, phone string) (*MemberBinding, error) {
	var b MemberBinding
	err := p.Pool.QueryRow(ctx, `SELECT id,"tenantId",COALESCE(name,''),COALESCE(role,'creator'),COALESCE(status,'active') FROM "Member" WHERE phone=$1`, phone).Scan(
		&b.MemberID, &b.TenantID, &b.Name, &b.Role, &b.Status)
	if err != nil {
		return nil, nil
	}
	return &b, nil
}

func (p *Postgres) TenantSuspendedReason(ctx context.Context, tenantID string) (bool, string, error) {
	var status string
	var reason *string
	err := p.Pool.QueryRow(ctx, `SELECT COALESCE(status,'active'), "suspendReason" FROM "Tenant" WHERE id=$1`, tenantID).Scan(&status, &reason)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return false, "", nil
		}
		return false, "", err
	}
	if status == "suspended" {
		r := ""
		if reason != nil {
			r = *reason
		}
		return true, r, nil
	}
	return false, "", nil
}

func (p *Postgres) AcceptTargetedInvite(ctx context.Context, inviteID, memberID, legalVersion string) error {
	_, _ = p.Pool.Exec(ctx, `UPDATE "Invite" SET status='accepted',"acceptedAt"=now() WHERE id=$1`, inviteID)
	return p.RecordMemberConsent(ctx, memberID, legalVersion)
}

func (p *Postgres) JoinPhoneByInvite(ctx context.Context, inviteID, tenantID, role, phone, legalVersion string) (*MemberBinding, error) {
	tx, err := p.Pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	tag, err := tx.Exec(ctx, `UPDATE "Invite" SET status='accepted',"acceptedAt"=now() WHERE id=$1 AND status='pending'`, inviteID)
	if err != nil || tag.RowsAffected() == 0 {
		return nil, err
	}
	suffix := phone
	if len(phone) >= 4 {
		suffix = phone[len(phone)-4:]
	}
	name := "用户" + suffix
	memberID := newCUIDish()
	if _, err := tx.Exec(ctx, `INSERT INTO "Member"(id,"tenantId",name,phone,role,status,"consentAt","consentVersion") VALUES($1,$2,$3,$4,$5,'active',now(),$6)`,
		memberID, tenantID, name, phone, role, legalVersion); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return &MemberBinding{MemberID: memberID, TenantID: tenantID, Name: name, Role: role, Status: "active"}, nil
}

func (p *Postgres) ProvisionPhoneUser(ctx context.Context, phone, legalVersion string) (*MemberBinding, error) {
	suffix := phone
	if len(phone) >= 4 {
		suffix = phone[len(phone)-4:]
	}
	name := "用户" + suffix
	tx, err := p.Pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	tenantID, wsID, memberID, accID := newCUIDish(), newCUIDish(), newCUIDish(), newCUIDish()
	if _, err := tx.Exec(ctx, `INSERT INTO "Tenant"(id,name,plan,"planExpiresAt") VALUES($1,$2,'trial',$3)`,
		tenantID, "尾号 "+suffix+" 的工作室", time.Now().Add(TrialDays*24*time.Hour)); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO "Workspace"(id,"tenantId",name) VALUES($1,$2,'主工作区')`, wsID, tenantID); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO "Member"(id,"tenantId",name,phone,role,status,"consentAt","consentVersion") VALUES($1,$2,$3,$4,'owner','active',now(),$5)`,
		memberID, tenantID, name, phone, legalVersion); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO "CreatorAccount"(id,"workspaceId",name,platform,"personaCard","styleFingerprint") VALUES($1,$2,'我的账号','multi',$3,'{"voice":[],"format":[],"topic":[]}')`,
		accID, wsID, emptyPersonaJSON); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return &MemberBinding{MemberID: memberID, TenantID: tenantID, Name: name, Role: "owner", Status: "active"}, nil
}

func (p *Postgres) RecordMemberConsent(ctx context.Context, memberID, legalVersion string) error {
	_, err := p.Pool.Exec(ctx, `UPDATE "Member" SET "consentAt"=now(),"consentVersion"=$2 WHERE id=$1 AND ("consentVersion" IS NULL OR "consentVersion"<>$2)`, memberID, legalVersion)
	return err
}

func (p *Postgres) EnsureDemoTenant(ctx context.Context) error {
	exp := time.Date(2099, 1, 1, 0, 0, 0, 0, time.UTC)
	_, err := p.Pool.Exec(ctx, `INSERT INTO "Tenant"(id,name,plan,"planExpiresAt",status) VALUES($1,'示例工作室（只读体验）','pro',$2,'active')
		ON CONFLICT (id) DO UPDATE SET plan='pro',"planExpiresAt"=$2,status='active'`, DemoTenantID, exp)
	if err != nil {
		return err
	}
	_, err = p.Pool.Exec(ctx, `INSERT INTO "Workspace"(id,"tenantId",name) VALUES($1,$2,'主工作区') ON CONFLICT (id) DO NOTHING`, DemoWorkspaceID, DemoTenantID)
	if err != nil {
		return err
	}
	_, err = p.Pool.Exec(ctx, `INSERT INTO "Member"(id,"tenantId",name,role,status) VALUES($1,$2,'体验访客','viewer','active')
		ON CONFLICT (id) DO UPDATE SET role='viewer',status='active'`, DemoMemberID, DemoTenantID)
	if err != nil {
		return err
	}
	persona := `{"identity":"独立开发者，测评过 200+ 款 AI 工具","audience":"想用 AI 提效但不想看营销软文的打工人与创作者","valueProp":"只讲自己真用过的工具，给出一手实测对比与避坑结论","canDo":["真实截图对比","优缺点直说","给出可复现步骤"],"cantDo":["收钱吹水","抄官方通稿","制造焦虑标题"],"tone":"克制、直接、像同事私下给你避坑","platforms":["xiaohongshu","bilibili"]}`
	style := `{"voice":["短句为主，少用形容词","先给结论再铺过程"],"format":["3 段式：痛点→实测→结论","数字具体到分钟与元"],"topic":["AI 写作","效率工作流","独立开发"]}`
	_, err = p.Pool.Exec(ctx, `INSERT INTO "CreatorAccount"(id,"workspaceId",name,platform,handle,"personaCard","styleFingerprint","createdAt","updatedAt")
		VALUES($1,$2,'AI 工具测评君','xiaohongshu','@ai_tool_lab',$3,$4,now(),now()) ON CONFLICT (id) DO NOTHING`,
		DemoAccountID, DemoWorkspaceID, persona, style)
	return err
}

func (p *Postgres) MembersByNameWithPassword(ctx context.Context, name string) ([]PasswordCandidate, error) {
	rows, err := p.Pool.Query(ctx, `SELECT m.id, m."tenantId", m."passwordHash", COALESCE(t.status,'active'), t."suspendReason"
		FROM "Member" m JOIN "Tenant" t ON t.id=m."tenantId"
		WHERE m.name=$1 AND COALESCE(m.status,'active')='active' AND m."passwordHash" IS NOT NULL`, name)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []PasswordCandidate
	for rows.Next() {
		var c PasswordCandidate
		if err := rows.Scan(&c.MemberID, &c.TenantID, &c.PasswordHash, &c.TenantStatus, &c.SuspendedReason); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (p *Postgres) IsSetupInitialized(ctx context.Context) (bool, error) {
	var val string
	if err := p.Pool.QueryRow(ctx, `SELECT value FROM "PlatformSetting" WHERE key='setup.initialized'`).Scan(&val); err == nil && val == "1" {
		return true, nil
	}
	var memberID string
	if err := p.Pool.QueryRow(ctx, `SELECT id FROM "Member" WHERE "passwordHash" IS NOT NULL LIMIT 1`).Scan(&memberID); err == nil && memberID != "" {
		_, _ = p.Pool.Exec(ctx, `INSERT INTO "PlatformSetting"(key,value,"updatedBy","updatedAt") VALUES('setup.initialized','1','auto-migrate',now()) ON CONFLICT (key) DO UPDATE SET value='1',"updatedAt"=now()`)
		return true, nil
	}
	return false, nil
}

func (p *Postgres) CompleteSetup(ctx context.Context, adminName, passwordHash, orgName string, llm *SetupLLMInput) (string, bool, error) {
	tx, err := p.Pool.Begin(ctx)
	if err != nil {
		return "", false, err
	}
	defer tx.Rollback(ctx)
	var flag string
	if err := tx.QueryRow(ctx, `SELECT value FROM "PlatformSetting" WHERE key='setup.initialized'`).Scan(&flag); err == nil && flag == "1" {
		return "", true, nil
	}
	var pwdID string
	if err := tx.QueryRow(ctx, `SELECT id FROM "Member" WHERE "passwordHash" IS NOT NULL LIMIT 1`).Scan(&pwdID); err == nil && pwdID != "" {
		return "", true, nil
	}
	var tenantID string
	if err := tx.QueryRow(ctx, `SELECT id FROM "Tenant" ORDER BY "createdAt" ASC LIMIT 1`).Scan(&tenantID); err == nil && tenantID != "" {
		_, _ = tx.Exec(ctx, `UPDATE "Tenant" SET name=$2, plan='enterprise' WHERE id=$1`, tenantID, orgName)
	} else {
		tenantID = newCUIDish()
		if _, err := tx.Exec(ctx, `INSERT INTO "Tenant"(id,name,plan) VALUES($1,$2,'enterprise')`, tenantID, orgName); err != nil {
			return "", false, err
		}
	}
	var wsID string
	if err := tx.QueryRow(ctx, `SELECT id FROM "Workspace" WHERE "tenantId"=$1 ORDER BY "createdAt" ASC LIMIT 1`, tenantID).Scan(&wsID); err != nil || wsID == "" {
		wsID = newCUIDish()
		if _, err := tx.Exec(ctx, `INSERT INTO "Workspace"(id,"tenantId",name) VALUES($1,$2,'主工作区')`, wsID, tenantID); err != nil {
			return "", false, err
		}
	}
	var accID string
	if err := tx.QueryRow(ctx, `SELECT id FROM "CreatorAccount" WHERE "workspaceId"=$1 LIMIT 1`, wsID).Scan(&accID); err != nil || accID == "" {
		accID = newCUIDish()
		if _, err := tx.Exec(ctx, `INSERT INTO "CreatorAccount"(id,"workspaceId",name,platform,"personaCard","styleFingerprint") VALUES($1,$2,'主账号','multi',$3,'{"voice":[],"format":[],"topic":[]}')`,
			accID, wsID, emptyPersonaJSON); err != nil {
			return "", false, err
		}
	}
	memberID := newCUIDish()
	if _, err := tx.Exec(ctx, `INSERT INTO "Member"(id,"tenantId",name,"passwordHash",role,status) VALUES($1,$2,$3,$4,'owner','active')`,
		memberID, tenantID, adminName, passwordHash); err != nil {
		return "", false, err
	}
	if llm != nil && llm.APIKeyEnc != "" {
		_, _ = tx.Exec(ctx, `UPDATE "ModelProvider" SET "isDefault"=false WHERE "tenantId"=$1`, tenantID)
		_, _ = tx.Exec(ctx, `INSERT INTO "ModelProvider"(id,"tenantId",label,vendor,"baseUrl",model,"apiKeyEnc",region,"isDefault",routing,status,"updatedAt")
			VALUES($1,$2,$3,$4,$5,$6,$7,'cn',true,'{}','ok',now())`,
			newCUIDish(), tenantID, llm.Vendor+" · "+llm.Model, llm.Vendor, llm.BaseURL, llm.Model, llm.APIKeyEnc)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO "PlatformSetting"(key,value,"updatedBy","updatedAt") VALUES('setup.initialized','1',$1,now())
		ON CONFLICT (key) DO UPDATE SET value='1',"updatedBy"=$1,"updatedAt"=now()`, memberID); err != nil {
		return "", false, err
	}
	if err := tx.Commit(ctx); err != nil {
		return "", false, err
	}
	return memberID, false, nil
}

func (p *Postgres) AccountExistsInWorkspace(ctx context.Context, workspaceID, accountID string) (bool, error) {
	var id string
	err := p.Pool.QueryRow(ctx, `SELECT id FROM "CreatorAccount" WHERE id=$1 AND "workspaceId"=$2`, accountID, workspaceID).Scan(&id)
	return err == nil && id != "", nil
}

func (p *Postgres) AccountCreate(ctx context.Context, workspaceID, name, platform string, handle *string) (string, error) {
	id := newCUIDish()
	_, err := p.Pool.Exec(ctx, `INSERT INTO "CreatorAccount"(id,"workspaceId",name,platform,handle,"personaCard","styleFingerprint")
		VALUES($1,$2,$3,$4,$5,$6,'{"voice":[],"format":[],"topic":[]}')`,
		id, workspaceID, name, platform, handle, emptyPersonaJSON)
	if err != nil {
		return "", err
	}
	return id, nil
}

func (p *Postgres) AccountUpdate(ctx context.Context, workspaceID, accountID, name, platform string, handle *string) (bool, error) {
	tag, err := p.Pool.Exec(ctx, `UPDATE "CreatorAccount" SET name=$3,platform=$4,handle=$5 WHERE id=$1 AND "workspaceId"=$2`,
		accountID, workspaceID, name, platform, handle)
	return tag.RowsAffected() > 0, err
}

func (p *Postgres) AccountArchive(ctx context.Context, workspaceID, accountID string) (string, error) {
	var activeCount int
	_ = p.Pool.QueryRow(ctx, `SELECT count(*) FROM "CreatorAccount" WHERE "workspaceId"=$1 AND COALESCE(status,'active')='active'`, workspaceID).Scan(&activeCount)
	if activeCount <= 1 {
		return "至少保留一个活跃账号", nil
	}
	tag, err := p.Pool.Exec(ctx, `UPDATE "CreatorAccount" SET status='archived' WHERE id=$1 AND "workspaceId"=$2`, accountID, workspaceID)
	if err != nil {
		return "", err
	}
	if tag.RowsAffected() == 0 {
		return "账号不存在", nil
	}
	return "", nil
}

func (p *Postgres) AccountRestore(ctx context.Context, workspaceID, accountID string) (bool, error) {
	tag, err := p.Pool.Exec(ctx, `UPDATE "CreatorAccount" SET status='active' WHERE id=$1 AND "workspaceId"=$2`, accountID, workspaceID)
	return tag.RowsAffected() > 0, err
}

func (p *Postgres) AccountInventory(ctx context.Context, workspaceID, accountID string) ([]AccountInventoryRow, bool, error) {
	ok, err := p.AccountExistsInWorkspace(ctx, workspaceID, accountID)
	if err != nil || !ok {
		return nil, false, err
	}
	count := func(q string) int {
		var n int
		_ = p.Pool.QueryRow(ctx, q, accountID).Scan(&n)
		return n
	}
	return []AccountInventoryRow{
		{Key: "topicIdea", Label: "选题", Count: count(`SELECT count(*) FROM "TopicIdea" WHERE "accountId"=$1`)},
		{Key: "draft", Label: "草稿", Count: count(`SELECT count(*) FROM "Draft" WHERE "accountId"=$1`)},
		{Key: "publishRecord", Label: "发布记录", Count: count(`SELECT count(*) FROM "PublishRecord" WHERE "accountId"=$1`)},
		{Key: "ownPost", Label: "历史作品", Count: count(`SELECT count(*) FROM "OwnPost" WHERE "accountId"=$1`)},
		{Key: "accountDailyStat", Label: "每日账号数据", Count: count(`SELECT count(*) FROM "AccountDailyStat" WHERE "accountId"=$1`)},
		{Key: "audienceProfile", Label: "受众画像", Count: count(`SELECT count(*) FROM "AudienceProfile" WHERE "accountId"=$1`)},
		{Key: "material", Label: "素材", Count: count(`SELECT count(*) FROM "Material" WHERE "accountId"=$1`)},
		{Key: "memoryEntry", Label: "长期记忆", Count: count(`SELECT count(*) FROM "MemoryEntry" WHERE "accountId"=$1`)},
		{Key: "reviewReport", Label: "复盘报告", Count: count(`SELECT count(*) FROM "ReviewReport" WHERE "accountId"=$1`)},
		{Key: "advisorSession", Label: "智囊团会话", Count: count(`SELECT count(*) FROM "AdvisorSession" WHERE "accountId"=$1`)},
		{Key: "advisorPersona", Label: "智囊团人物卡", Count: count(`SELECT count(*) FROM "AdvisorPersona" WHERE "accountId"=$1`)},
		{Key: "personaVersion", Label: "人设版本历史", Count: count(`SELECT count(*) FROM "PersonaVersion" WHERE "accountId"=$1`)},
		{Key: "inspirationItem", Label: "灵感", Count: count(`SELECT count(*) FROM "InspirationItem" WHERE "accountId"=$1`)},
		{Key: "readerComment", Label: "读者原声", Count: count(`SELECT count(*) FROM "ReaderComment" WHERE "accountId"=$1`)},
		{Key: "mediaAsset", Label: "封面与形象素材", Count: count(`SELECT count(*) FROM "MediaAsset" WHERE "accountId"=$1`)},
		{Key: "notification", Label: "通知", Count: count(`SELECT count(*) FROM "Notification" WHERE "accountId"=$1`)},
		{Key: "collectionRun", Label: "采集台账", Count: count(`SELECT count(*) FROM "CollectionRun" WHERE scope='self' AND "targetId"=$1`)},
		{Key: "scheduledAgent", Label: "定时智能体", Count: count(`SELECT count(*) FROM "ScheduledAgent" WHERE "accountId"=$1`)},
	}, true, nil
}

func (p *Postgres) AccountMerge(ctx context.Context, workspaceID, sourceID, targetID string) (MergeResult, error) {
	if sourceID == "" || targetID == "" {
		return MergeResult{Error: "请选择要合并的两个账号"}, nil
	}
	if sourceID == targetID {
		return MergeResult{Error: "不能把账号合并到它自己"}, nil
	}
	tx, err := p.Pool.Begin(ctx)
	if err != nil {
		return MergeResult{}, err
	}
	defer tx.Rollback(ctx)
	var srcName, srcPlat, tgtName, tgtPlat string
	if err := tx.QueryRow(ctx, `SELECT name,platform FROM "CreatorAccount" WHERE id=$1 AND "workspaceId"=$2`, sourceID, workspaceID).Scan(&srcName, &srcPlat); err != nil {
		return MergeResult{Error: "账号不存在或不属于当前工作区"}, nil
	}
	if err := tx.QueryRow(ctx, `SELECT name,platform FROM "CreatorAccount" WHERE id=$1 AND "workspaceId"=$2`, targetID, workspaceID).Scan(&tgtName, &tgtPlat); err != nil {
		return MergeResult{Error: "账号不存在或不属于当前工作区"}, nil
	}
	if srcPlat != tgtPlat && tgtPlat != "multi" {
		return MergeResult{
			Error: "保留的账号是「" + storePlatformLabel(tgtPlat) + "」，被合并的是「" + storePlatformLabel(srcPlat) + "」——两个平台的数据混在一个号下，平台基线和算法教练就都不准了。确实是同一个人在多个平台，请先把保留账号的平台改成「多平台」再合并。",
		}, nil
	}
	var moved, dropped []MergeCountRow
	addMoved := func(label string, n int64) {
		if n > 0 {
			moved = append(moved, MergeCountRow{Label: label, Count: int(n)})
		}
	}
	addDropped := func(label string, n int64) {
		if n > 0 {
			dropped = append(dropped, MergeCountRow{Label: label, Count: int(n)})
		}
	}
	// 1. 发布记录：先处理撞唯一键 (accountId, platformItemId)
	_, _ = tx.Exec(ctx, `UPDATE "PerformanceSnapshot" ps SET "publishId"=tgt.id
		FROM "PublishRecord" src JOIN "PublishRecord" tgt ON tgt."accountId"=$2 AND tgt."platformItemId"=src."platformItemId"
		WHERE src."accountId"=$1 AND src."platformItemId" IS NOT NULL AND ps."publishId"=src.id`, sourceID, targetID)
	if tag, err := tx.Exec(ctx, `DELETE FROM "PublishRecord" src USING "PublishRecord" tgt
		WHERE src."accountId"=$1 AND tgt."accountId"=$2 AND src."platformItemId" IS NOT NULL AND src."platformItemId"=tgt."platformItemId"`, sourceID, targetID); err == nil {
		addDropped("发布记录", tag.RowsAffected())
	}
	if tag, err := tx.Exec(ctx, `UPDATE "PublishRecord" SET "accountId"=$2 WHERE "accountId"=$1`, sourceID, targetID); err == nil {
		addMoved("发布记录", tag.RowsAffected())
	}
	// 2. 每日账号数据：撞唯一键 (accountId, platform, date)
	if tag, err := tx.Exec(ctx, `DELETE FROM "AccountDailyStat" src USING "AccountDailyStat" tgt
		WHERE src."accountId"=$1 AND tgt."accountId"=$2 AND src.platform=tgt.platform AND src.date=tgt.date`, sourceID, targetID); err == nil {
		addDropped("每日账号数据", tag.RowsAffected())
	}
	if tag, err := tx.Exec(ctx, `UPDATE "AccountDailyStat" SET "accountId"=$2 WHERE "accountId"=$1`, sourceID, targetID); err == nil {
		addMoved("每日账号数据", tag.RowsAffected())
	}
	// 3. 受众画像：撞唯一键 (accountId, platform)
	if tag, err := tx.Exec(ctx, `DELETE FROM "AudienceProfile" src USING "AudienceProfile" tgt
		WHERE src."accountId"=$1 AND tgt."accountId"=$2 AND src.platform=tgt.platform`, sourceID, targetID); err == nil {
		addDropped("受众画像", tag.RowsAffected())
	}
	if tag, err := tx.Exec(ctx, `UPDATE "AudienceProfile" SET "accountId"=$2 WHERE "accountId"=$1`, sourceID, targetID); err == nil {
		addMoved("受众画像", tag.RowsAffected())
	}
	// 4. 智囊团人物卡：撞唯一键 (accountId, key)
	if tag, err := tx.Exec(ctx, `DELETE FROM "AdvisorPersona" src USING "AdvisorPersona" tgt
		WHERE src."accountId"=$1 AND tgt."accountId"=$2 AND src.key=tgt.key`, sourceID, targetID); err == nil {
		addDropped("智囊团人物卡", tag.RowsAffected())
	}
	if tag, err := tx.Exec(ctx, `UPDATE "AdvisorPersona" SET "accountId"=$2 WHERE "accountId"=$1`, sourceID, targetID); err == nil {
		addMoved("智囊团人物卡", tag.RowsAffected())
	}
	// 5. 无唯一键约束表直接搬
	moveTable := func(label, sql string) {
		if tag, err := tx.Exec(ctx, sql, sourceID, targetID); err == nil {
			addMoved(label, tag.RowsAffected())
		}
	}
	moveTable("选题", `UPDATE "TopicIdea" SET "accountId"=$2 WHERE "accountId"=$1`)
	moveTable("草稿", `UPDATE "Draft" SET "accountId"=$2 WHERE "accountId"=$1`)
	moveTable("历史作品", `UPDATE "OwnPost" SET "accountId"=$2 WHERE "accountId"=$1`)
	moveTable("素材", `UPDATE "Material" SET "accountId"=$2 WHERE "accountId"=$1`)
	moveTable("长期记忆", `UPDATE "MemoryEntry" SET "accountId"=$2 WHERE "accountId"=$1`)
	moveTable("复盘报告", `UPDATE "ReviewReport" SET "accountId"=$2 WHERE "accountId"=$1`)
	moveTable("智囊团会话", `UPDATE "AdvisorSession" SET "accountId"=$2 WHERE "accountId"=$1`)
	moveTable("灵感", `UPDATE "InspirationItem" SET "accountId"=$2 WHERE "accountId"=$1`)
	moveTable("读者原声", `UPDATE "ReaderComment" SET "accountId"=$2 WHERE "accountId"=$1`)
	moveTable("封面与形象素材", `UPDATE "MediaAsset" SET "accountId"=$2 WHERE "accountId"=$1`)
	moveTable("通知", `UPDATE "Notification" SET "accountId"=$2 WHERE "accountId"=$1`)
	moveTable("群绑定", `UPDATE "BotConversation" SET "accountId"=$2 WHERE "accountId"=$1`)
	moveTable("采集台账", `UPDATE "CollectionRun" SET "targetId"=$2 WHERE scope='self' AND "targetId"=$1`)
	moveTable("定时智能体", `UPDATE "ScheduledAgent" SET "accountId"=$2 WHERE "accountId"=$1`)
	moveTable("浏览器任务", `UPDATE "BrowserTask" SET "accountId"=$2 WHERE "accountId"=$1`)

	var versions int64
	_ = tx.QueryRow(ctx, `SELECT count(*) FROM "PersonaVersion" WHERE "accountId"=$1`, sourceID).Scan(&versions)
	addDropped("人设版本历史", versions)
	if _, err := tx.Exec(ctx, `DELETE FROM "CreatorAccount" WHERE id=$1`, sourceID); err != nil {
		return MergeResult{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return MergeResult{}, err
	}
	if moved == nil {
		moved = []MergeCountRow{}
	}
	if dropped == nil {
		dropped = []MergeCountRow{}
	}
	return MergeResult{OK: true, SourceName: srcName, TargetName: tgtName, Moved: moved, Dropped: dropped}, nil
}

func (p *Postgres) AccountDelete(ctx context.Context, workspaceID, accountID, confirmName string) (string, string, error) {
	tx, err := p.Pool.Begin(ctx)
	if err != nil {
		return "", "", err
	}
	defer tx.Rollback(ctx)
	var name, status string
	if err := tx.QueryRow(ctx, `SELECT name, COALESCE(status,'active') FROM "CreatorAccount" WHERE id=$1 AND "workspaceId"=$2`, accountID, workspaceID).Scan(&name, &status); err != nil {
		return "", "账号不存在或不属于当前工作区", nil
	}
	if status == "active" {
		return "", "只有已归档的账号能删除：先归档，确认没有在用的东西，再回来删。", nil
	}
	if strings.TrimSpace(confirmName) != name {
		return "", "请完整输入账号名称「" + name + "」以确认删除", nil
	}
	var total int
	_ = tx.QueryRow(ctx, `SELECT count(*) FROM "CreatorAccount" WHERE "workspaceId"=$1`, workspaceID).Scan(&total)
	if total <= 1 {
		return "", "至少保留一个账号", nil
	}
	_, _ = tx.Exec(ctx, `DELETE FROM "MemoryEntry" WHERE "accountId"=$1`, accountID)
	_, _ = tx.Exec(ctx, `DELETE FROM "Notification" WHERE "accountId"=$1`, accountID)
	_, _ = tx.Exec(ctx, `UPDATE "BotConversation" SET "accountId"=NULL WHERE "accountId"=$1`, accountID)
	_, _ = tx.Exec(ctx, `UPDATE "InspirationItem" SET "accountId"=NULL WHERE "accountId"=$1`, accountID)
	_, _ = tx.Exec(ctx, `UPDATE "ReaderComment" SET "accountId"=NULL WHERE "accountId"=$1`, accountID)
	_, _ = tx.Exec(ctx, `UPDATE "MediaAsset" SET "accountId"=NULL WHERE "accountId"=$1`, accountID)
	_, _ = tx.Exec(ctx, `DELETE FROM "ScheduledAgent" WHERE "accountId"=$1`, accountID)
	_, _ = tx.Exec(ctx, `DELETE FROM "BrowserTask" WHERE "accountId"=$1`, accountID)
	if _, err := tx.Exec(ctx, `DELETE FROM "CreatorAccount" WHERE id=$1`, accountID); err != nil {
		return "", "", err
	}
	if err := tx.Commit(ctx); err != nil {
		return "", "", err
	}
	return name, "", nil
}

func (p *Postgres) RecordCrawlerHit(ctx context.Context, agent, purpose, path, day string, now time.Time) error {
	_, err := p.Pool.Exec(ctx, `INSERT INTO "AiCrawlerHit"(id,agent,purpose,path,day,count,"firstAt","lastAt")
		VALUES($1,$2,$3,$4,$5,1,$6,$6)
		ON CONFLICT (agent,path,day) DO UPDATE SET count="AiCrawlerHit".count+1,"lastAt"=$6`,
		newCUIDish(), agent, purpose, path, day, now)
	return err
}

// ── Memory ──

func (m *Memory) RecentCodeExists(_ context.Context, phone string, _ time.Time) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := len(m.Codes) - 1; i >= 0; i-- {
		c := m.Codes[i]
		if c.Phone == phone && !c.Consumed && c.ExpiresAt.After(time.Now().Add(4*time.Minute)) {
			return true, nil
		}
	}
	return false, nil
}

func (m *Memory) ResolveInvite(_ context.Context, token string) (*InvitePreview, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	tok := strings.TrimSpace(token)
	if tok == "" {
		return nil, nil
	}
	for _, iv := range m.Invites {
		if iv.Token == tok && iv.Status == "pending" && iv.ExpiresAt.After(time.Now()) {
			tName := "测试工作室"
			for _, t := range m.OpsTenantsSeed {
				if t.ID == iv.TenantID && t.Name != "" {
					tName = t.Name
				}
			}
			return &InvitePreview{ID: iv.ID, TenantID: iv.TenantID, TenantName: tName, Phone: iv.Phone, Role: iv.Role, Token: iv.Token}, nil
		}
	}
	return nil, nil
}

func (m *Memory) MemberByPhoneFull(_ context.Context, phone string) (*MemberBinding, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, r := range m.Members {
		if r.Phone != nil && *r.Phone == phone {
			st := r.Status
			if st == "" {
				st = "active"
			}
			role := r.Role
			if role == "" {
				role = "creator"
			}
			return &MemberBinding{MemberID: r.ID, TenantID: r.TenantID, Name: r.Name, Role: role, Status: st}, nil
		}
	}
	return nil, nil
}

func (m *Memory) TenantSuspendedReason(_ context.Context, tenantID string) (bool, string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, t := range m.OpsTenantsSeed {
		if t.ID == tenantID && t.Status == "suspended" {
			return true, "", nil
		}
	}
	return false, "", nil
}

func (m *Memory) AcceptTargetedInvite(_ context.Context, inviteID, _, _ string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.Invites {
		if m.Invites[i].ID == inviteID {
			m.Invites[i].Status = "accepted"
		}
	}
	return nil
}

func (m *Memory) JoinPhoneByInvite(_ context.Context, inviteID, tenantID, role, phone, _ string) (*MemberBinding, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.Invites {
		if m.Invites[i].ID == inviteID {
			m.Invites[i].Status = "accepted"
		}
	}
	suffix := phone
	if len(phone) >= 4 {
		suffix = phone[len(phone)-4:]
	}
	name := "用户" + suffix
	id := newCUIDish()
	ph := phone
	m.Members = append(m.Members, MemberRecord{ID: id, TenantID: tenantID, Name: name, Phone: &ph, Role: role, Status: "active", CreatedAt: time.Now()})
	return &MemberBinding{MemberID: id, TenantID: tenantID, Name: name, Role: role, Status: "active"}, nil
}

func (m *Memory) ProvisionPhoneUser(_ context.Context, phone, _ string) (*MemberBinding, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	suffix := phone
	if len(phone) >= 4 {
		suffix = phone[len(phone)-4:]
	}
	name := "用户" + suffix
	tenantID, wsID, memberID, accID := newCUIDish(), newCUIDish(), newCUIDish(), newCUIDish()
	if m.Workspaces == nil {
		m.Workspaces = map[string]Workspace{}
	}
	if m.Accounts == nil {
		m.Accounts = map[string][]Account{}
	}
	m.Workspaces[wsID] = Workspace{ID: wsID, TenantID: tenantID, Name: "主工作区"}
	ph := phone
	m.Members = append(m.Members, MemberRecord{ID: memberID, TenantID: tenantID, Name: name, Phone: &ph, Role: "owner", Status: "active", CreatedAt: time.Now()})
	m.Accounts[wsID] = []Account{{ID: accID, Name: "我的账号", Platform: "multi", Status: "active"}}
	if m.TenantPlanSeed == nil {
		m.TenantPlanSeed = map[string]struct {
			Plan      string
			ExpiresAt *time.Time
		}{}
	}
	exp := time.Now().Add(TrialDays * 24 * time.Hour)
	m.TenantPlanSeed[tenantID] = struct {
		Plan      string
		ExpiresAt *time.Time
	}{Plan: "trial", ExpiresAt: &exp}
	return &MemberBinding{MemberID: memberID, TenantID: tenantID, Name: name, Role: "owner", Status: "active"}, nil
}

func (m *Memory) RecordMemberConsent(_ context.Context, _, _ string) error {
	return nil
}

func (m *Memory) EnsureDemoTenant(_ context.Context) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.Workspaces == nil {
		m.Workspaces = map[string]Workspace{}
	}
	if m.Accounts == nil {
		m.Accounts = map[string][]Account{}
	}
	m.Workspaces[DemoWorkspaceID] = Workspace{ID: DemoWorkspaceID, TenantID: DemoTenantID, Name: "主工作区"}
	hasMember := false
	for _, r := range m.Members {
		if r.ID == DemoMemberID {
			hasMember = true
			break
		}
	}
	if !hasMember {
		m.Members = append(m.Members, MemberRecord{ID: DemoMemberID, TenantID: DemoTenantID, Name: "体验访客", Role: "viewer", Status: "active", CreatedAt: time.Now()})
	}
	if len(m.Accounts[DemoWorkspaceID]) == 0 {
		m.Accounts[DemoWorkspaceID] = []Account{{ID: DemoAccountID, Name: "AI 工具测评君", Platform: "xiaohongshu", Handle: "@ai_tool_lab", Status: "active"}}
	}
	return nil
}

func (m *Memory) MembersByNameWithPassword(_ context.Context, name string) ([]PasswordCandidate, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []PasswordCandidate
	for _, r := range m.Members {
		if r.Name == name && (r.Status == "" || r.Status == "active") {
			if h := m.MemberPasswords[r.ID]; h != "" {
				tStatus := "active"
				for _, t := range m.OpsTenantsSeed {
					if t.ID == r.TenantID {
						tStatus = t.Status
					}
				}
				out = append(out, PasswordCandidate{MemberID: r.ID, TenantID: r.TenantID, PasswordHash: h, TenantStatus: tStatus})
			}
		}
	}
	return out, nil
}

func (m *Memory) IsSetupInitialized(_ context.Context) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.OpsSettings != nil && m.OpsSettings["setup.initialized"] == "1" {
		return true, nil
	}
	for _, h := range m.MemberPasswords {
		if h != "" {
			if m.OpsSettings == nil {
				m.OpsSettings = map[string]string{}
			}
			m.OpsSettings["setup.initialized"] = "1"
			return true, nil
		}
	}
	return false, nil
}

func (m *Memory) CompleteSetup(_ context.Context, adminName, passwordHash, orgName string, llm *SetupLLMInput) (string, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.OpsSettings != nil && m.OpsSettings["setup.initialized"] == "1" {
		return "", true, nil
	}
	for _, h := range m.MemberPasswords {
		if h != "" {
			return "", true, nil
		}
	}
	tenantID, wsID, accID, memberID := "t1", "ws1", "acc1", newCUIDish()
	if m.Workspaces == nil {
		m.Workspaces = map[string]Workspace{}
	}
	if len(m.Workspaces) == 0 {
		m.Workspaces[wsID] = Workspace{ID: wsID, TenantID: tenantID, Name: "主工作区"}
	} else {
		for _, w := range m.Workspaces {
			wsID = w.ID
			tenantID = w.TenantID
			break
		}
	}
	if m.Accounts == nil {
		m.Accounts = map[string][]Account{}
	}
	if len(m.Accounts[wsID]) == 0 {
		m.Accounts[wsID] = []Account{{ID: accID, Name: "主账号", Platform: "multi", Status: "active"}}
	}
	m.Members = append(m.Members, MemberRecord{ID: memberID, TenantID: tenantID, Name: adminName, Role: "owner", Status: "active", CreatedAt: time.Now()})
	if m.MemberPasswords == nil {
		m.MemberPasswords = map[string]string{}
	}
	m.MemberPasswords[memberID] = passwordHash
	if llm != nil && llm.APIKeyEnc != "" {
		m.KeysProviders = append(m.KeysProviders, KeysProvider{
			ID: newCUIDish(), TenantID: tenantID, Label: llm.Vendor + " · " + llm.Model,
			Vendor: llm.Vendor, BaseURL: llm.BaseURL, Model: llm.Model, APIKeyEnc: llm.APIKeyEnc,
			Region: "cn", IsDefault: true, Routing: "{}", Status: "ok",
		})
	}
	if m.OpsSettings == nil {
		m.OpsSettings = map[string]string{}
	}
	m.OpsSettings["setup.initialized"] = "1"
	_ = orgName
	return memberID, false, nil
}

func (m *Memory) AccountExistsInWorkspace(_ context.Context, workspaceID, accountID string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, a := range m.Accounts[workspaceID] {
		if a.ID == accountID {
			return true, nil
		}
	}
	return false, nil
}

func (m *Memory) AccountCreate(_ context.Context, workspaceID, name, platform string, handle *string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.Accounts == nil {
		m.Accounts = map[string][]Account{}
	}
	id := newCUIDish()
	h := ""
	if handle != nil {
		h = *handle
	}
	m.Accounts[workspaceID] = append(m.Accounts[workspaceID], Account{ID: id, Name: name, Platform: platform, Handle: h, Status: "active"})
	return id, nil
}

func (m *Memory) AccountUpdate(_ context.Context, workspaceID, accountID, name, platform string, handle *string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	accs := m.Accounts[workspaceID]
	for i := range accs {
		if accs[i].ID == accountID {
			accs[i].Name = name
			accs[i].Platform = platform
			if handle != nil {
				accs[i].Handle = *handle
			} else {
				accs[i].Handle = ""
			}
			m.Accounts[workspaceID] = accs
			return true, nil
		}
	}
	return false, nil
}

func (m *Memory) AccountArchive(_ context.Context, workspaceID, accountID string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	accs := m.Accounts[workspaceID]
	activeCount := 0
	idx := -1
	for i, a := range accs {
		if a.Status == "" || a.Status == "active" {
			activeCount++
		}
		if a.ID == accountID {
			idx = i
		}
	}
	if activeCount <= 1 {
		return "至少保留一个活跃账号", nil
	}
	if idx < 0 {
		return "账号不存在", nil
	}
	accs[idx].Status = "archived"
	m.Accounts[workspaceID] = accs
	return "", nil
}

func (m *Memory) AccountRestore(_ context.Context, workspaceID, accountID string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	accs := m.Accounts[workspaceID]
	for i := range accs {
		if accs[i].ID == accountID {
			accs[i].Status = "active"
			m.Accounts[workspaceID] = accs
			return true, nil
		}
	}
	return false, nil
}

func (m *Memory) AccountInventory(_ context.Context, workspaceID, accountID string) ([]AccountInventoryRow, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	found := false
	for _, a := range m.Accounts[workspaceID] {
		if a.ID == accountID {
			found = true
			break
		}
	}
	if !found {
		return nil, false, nil
	}
	draftCount := 0
	for _, d := range m.Drafts {
		if d.AccountID == accountID {
			draftCount++
		}
	}
	return []AccountInventoryRow{
		{Key: "topicIdea", Label: "选题", Count: 0},
		{Key: "draft", Label: "草稿", Count: draftCount},
		{Key: "publishRecord", Label: "发布记录", Count: 0},
		{Key: "ownPost", Label: "历史作品", Count: 0},
		{Key: "accountDailyStat", Label: "每日账号数据", Count: 0},
		{Key: "audienceProfile", Label: "受众画像", Count: 0},
		{Key: "material", Label: "素材", Count: 0},
		{Key: "memoryEntry", Label: "长期记忆", Count: 0},
		{Key: "reviewReport", Label: "复盘报告", Count: 0},
		{Key: "advisorSession", Label: "智囊团会话", Count: 0},
		{Key: "advisorPersona", Label: "智囊团人物卡", Count: 0},
		{Key: "personaVersion", Label: "人设版本历史", Count: 0},
		{Key: "inspirationItem", Label: "灵感", Count: 0},
		{Key: "readerComment", Label: "读者原声", Count: 0},
		{Key: "mediaAsset", Label: "封面与形象素材", Count: 0},
		{Key: "notification", Label: "通知", Count: 0},
		{Key: "collectionRun", Label: "采集台账", Count: 0},
		{Key: "scheduledAgent", Label: "定时智能体", Count: 0},
	}, true, nil
}

func (m *Memory) AccountMerge(_ context.Context, workspaceID, sourceID, targetID string) (MergeResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if sourceID == "" || targetID == "" {
		return MergeResult{Error: "请选择要合并的两个账号"}, nil
	}
	if sourceID == targetID {
		return MergeResult{Error: "不能把账号合并到它自己"}, nil
	}
	accs := m.Accounts[workspaceID]
	var src, tgt *Account
	srcIdx := -1
	for i := range accs {
		if accs[i].ID == sourceID {
			c := accs[i]
			src = &c
			srcIdx = i
		}
		if accs[i].ID == targetID {
			c := accs[i]
			tgt = &c
		}
	}
	if src == nil || tgt == nil {
		return MergeResult{Error: "账号不存在或不属于当前工作区"}, nil
	}
	if src.Platform != tgt.Platform && tgt.Platform != "multi" {
		return MergeResult{
			Error: "保留的账号是「" + storePlatformLabel(tgt.Platform) + "」，被合并的是「" + storePlatformLabel(src.Platform) + "」——两个平台的数据混在一个号下，平台基线和算法教练就都不准了。确实是同一个人在多个平台，请先把保留账号的平台改成「多平台」再合并。",
		}, nil
	}
	movedDrafts := 0
	for i := range m.Drafts {
		if m.Drafts[i].AccountID == sourceID {
			m.Drafts[i].AccountID = targetID
			movedDrafts++
		}
	}
	m.Accounts[workspaceID] = append(accs[:srcIdx], accs[srcIdx+1:]...)
	moved := []MergeCountRow{}
	if movedDrafts > 0 {
		moved = append(moved, MergeCountRow{Label: "草稿", Count: movedDrafts})
	}
	return MergeResult{OK: true, SourceName: src.Name, TargetName: tgt.Name, Moved: moved, Dropped: []MergeCountRow{}}, nil
}

func (m *Memory) AccountDelete(_ context.Context, workspaceID, accountID, confirmName string) (string, string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	accs := m.Accounts[workspaceID]
	idx := -1
	for i, a := range accs {
		if a.ID == accountID {
			idx = i
			break
		}
	}
	if idx < 0 {
		return "", "账号不存在或不属于当前工作区", nil
	}
	acc := accs[idx]
	if acc.Status == "" || acc.Status == "active" {
		return "", "只有已归档的账号能删除：先归档，确认没有在用的东西，再回来删。", nil
	}
	if strings.TrimSpace(confirmName) != acc.Name {
		return "", "请完整输入账号名称「" + acc.Name + "」以确认删除", nil
	}
	if len(accs) <= 1 {
		return "", "至少保留一个账号", nil
	}
	m.Accounts[workspaceID] = append(accs[:idx], accs[idx+1:]...)
	return acc.Name, "", nil
}

func (m *Memory) RecordCrawlerHit(_ context.Context, agent, purpose, _, day string, now time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.CrawlerHitsSeed {
		if m.CrawlerHitsSeed[i].Agent == agent && m.CrawlerHitsSeed[i].Day == day {
			m.CrawlerHitsSeed[i].Count++
			m.CrawlerHitsSeed[i].LastAt = now
			return nil
		}
	}
	m.CrawlerHitsSeed = append(m.CrawlerHitsSeed, CrawlerHitRow{Agent: agent, Purpose: purpose, Day: day, Count: 1, LastAt: now})
	return nil
}

var _ = json.Marshal
