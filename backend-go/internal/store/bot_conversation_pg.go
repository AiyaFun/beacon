package store

import (
	"context"
	"encoding/json"
	"time"

	"iyunci.cn/beacon/internal/bot"
)

// ── BotConversation PG 会话存储（对位 lib/bot/conversation.ts）────────────────
// 实现 bot.ConversationStore（与 bot.MemoryConversationStore 同契约：1h turns TTL、
// 绑定不过期、待答槽 10 分钟/只等一条、TrimTurns 8×800）。接口无 ctx，内部用短超时。
// 内存实现契约测试在 internal/bot；PG 同库回放属验证债（待测试库）。

func botCtx() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), 5*time.Second)
}

func (p *Postgres) convRow(ctx context.Context, k bot.ChatKey) (accountID, agentID *string, turns string, turnsAt time.Time, pending *string, pendingAt *time.Time, err error) {
	err = p.Pool.QueryRow(ctx, `SELECT "accountId","agentTemplateId",turns,"turnsAt",pending,"pendingAt" FROM "BotConversation" WHERE "integrationId"=$1 AND "chatId"=$2`, k.IntegrationID, k.ChatID).
		Scan(&accountID, &agentID, &turns, &turnsAt, &pending, &pendingAt)
	if err != nil {
		return nil, nil, "", time.Time{}, nil, nil, err
	}
	return
}

// Load 对位 loadConversation。
func (p *Postgres) Load(k bot.ChatKey, now time.Time) bot.ConversationState {
	st := bot.ConversationState{Turns: []bot.BotTurn{}}
	if k.IntegrationID == "" || k.ChatID == "" {
		return st
	}
	ctx, cancel := botCtx()
	defer cancel()
	accountID, agentID, turns, turnsAt, pending, pendingAt, err := p.convRow(ctx, k)
	if err != nil {
		return st
	}
	if accountID != nil {
		st.AccountID = *accountID
	}
	if agentID != nil {
		st.AgentTemplateID = *agentID
	}
	if now.Sub(turnsAt) < bot.BotChatTTLMS*time.Millisecond {
		var parsed []bot.BotTurn
		if json.Unmarshal([]byte(turns), &parsed) == nil {
			st.Turns = bot.TrimTurns(parsed)
		}
	}
	if pending != nil && pendingAt != nil && now.Sub(*pendingAt) < bot.PendingTTLMS*time.Millisecond {
		var ask bot.PendingAsk
		if json.Unmarshal([]byte(*pending), &ask) == nil && ask.Kind == "account" && ask.Replay != "" && len(ask.Choices) > 0 {
			st.Pending = &ask
		}
	}
	return st
}

func (p *Postgres) convUpsert(ctx context.Context, k bot.ChatKey, setSQL string, args ...any) error {
	// 先 update，0 行再 insert（唯一键 integrationId+chatId）。
	full := append([]any{k.IntegrationID, k.ChatID}, args...)
	tag, err := p.Pool.Exec(ctx, `UPDATE "BotConversation" SET `+setSQL+`,"updatedAt"=now() WHERE "integrationId"=$1 AND "chatId"=$2`, full...)
	if err != nil {
		return err
	}
	if tag.RowsAffected() > 0 {
		return nil
	}
	_, err = p.Pool.Exec(ctx, `INSERT INTO "BotConversation" (id,"workspaceId","integrationId","chatId") VALUES ($1,$2,$3,$4) ON CONFLICT ("integrationId","chatId") DO NOTHING`, agentStepID(), k.WorkspaceID, k.IntegrationID, k.ChatID)
	if err != nil {
		return err
	}
	tag, err = p.Pool.Exec(ctx, `UPDATE "BotConversation" SET `+setSQL+`,"updatedAt"=now() WHERE "integrationId"=$1 AND "chatId"=$2`, full...)
	_ = tag
	return err
}

// SetPending 对位 setPending：存不下回 false。
func (p *Postgres) SetPending(k bot.ChatKey, ask bot.PendingAsk, now time.Time) bool {
	if k.IntegrationID == "" || k.ChatID == "" || ask.Replay == "" || len([]rune(ask.Replay)) > bot.PendingReplayMax || len(ask.Choices) == 0 {
		return false
	}
	ctx, cancel := botCtx()
	defer cancel()
	b, _ := json.Marshal(ask)
	return p.convUpsert(ctx, k, `pending=$3,"pendingAt"=$4`, string(b), now) == nil
}

// ClearPending 对位 clearPending。
func (p *Postgres) ClearPending(k bot.ChatKey) {
	if k.IntegrationID == "" || k.ChatID == "" {
		return
	}
	ctx, cancel := botCtx()
	defer cancel()
	_, _ = p.Pool.Exec(ctx, `UPDATE "BotConversation" SET pending=NULL,"pendingAt"=NULL,"updatedAt"=now() WHERE "integrationId"=$1 AND "chatId"=$2`, k.IntegrationID, k.ChatID)
}

// AppendTurns 对位 appendTurns（prev 由调用方从 Load 带回）。
func (p *Postgres) AppendTurns(k bot.ChatKey, add, prev []bot.BotTurn, now time.Time) {
	if k.IntegrationID == "" || k.ChatID == "" {
		return
	}
	ctx, cancel := botCtx()
	defer cancel()
	merged := bot.TrimTurns(append(append([]bot.BotTurn{}, prev...), add...))
	b, _ := json.Marshal(merged)
	_ = p.convUpsert(ctx, k, `turns=$3,"turnsAt"=$4`, string(b), now)
}

// BindAccount 对位 bindAccount。
func (p *Postgres) BindAccount(k bot.ChatKey, accountID string) bool {
	if k.IntegrationID == "" || k.ChatID == "" {
		return false
	}
	ctx, cancel := botCtx()
	defer cancel()
	return p.convUpsert(ctx, k, `"accountId"=$3`, accountID) == nil
}

// BindAgent 对位 bindAgent（智能体选择）。
func (p *Postgres) BindAgent(k bot.ChatKey, agentTemplateID string) bool {
	if k.IntegrationID == "" || k.ChatID == "" {
		return false
	}
	ctx, cancel := botCtx()
	defer cancel()
	return p.convUpsert(ctx, k, `"agentTemplateId"=$3`, agentTemplateID) == nil
}

// Reset 清上下文与待答槽，账号绑定保留。
func (p *Postgres) Reset(k bot.ChatKey) {
	if k.IntegrationID == "" || k.ChatID == "" {
		return
	}
	ctx, cancel := botCtx()
	defer cancel()
	_, _ = p.Pool.Exec(ctx, `UPDATE "BotConversation" SET turns='[]',pending=NULL,"pendingAt"=NULL,"updatedAt"=now() WHERE "integrationId"=$1 AND "chatId"=$2`, k.IntegrationID, k.ChatID)
}

// Touch 对位 touchConversation：每条入站计数 + 会话类型（空不覆盖）+ 最近时间。
func (p *Postgres) Touch(k bot.ChatKey, chatType string) {
	if k.IntegrationID == "" || k.ChatID == "" {
		return
	}
	ctx, cancel := botCtx()
	defer cancel()
	_ = p.convUpsert(ctx, k, `"chatType"=CASE WHEN $3<>'' THEN $3 ELSE "chatType" END,"msgCount"="msgCount"+1,"lastMessageAt"=now()`, chatType)
}

// TenantOfWorkspace 按工作区反查租户（bot 自由对话组装网关时用）。
func (p *Postgres) TenantOfWorkspace(ctx context.Context, workspaceID string) (string, error) {
	var tenant string
	err := p.Pool.QueryRow(ctx, `SELECT "tenantId" FROM "Workspace" WHERE id=$1`, workspaceID).Scan(&tenant)
	return tenant, err
}

// TenantOfWorkspace 内存实现（Workspaces 播种面）。
func (m *Memory) TenantOfWorkspace(_ context.Context, workspaceID string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if ws, ok := m.Workspaces[workspaceID]; ok {
		return ws.TenantID, nil
	}
	// 契约测试常用 Ingest/API 播种的工作区：从 IngestAuth 兜底找。
	for _, ia := range m.Ingest {
		if ia.Workspace.ID == workspaceID {
			return ia.Workspace.TenantID, nil
		}
	}
	return "", nil
}
