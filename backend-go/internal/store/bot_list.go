package store

import "context"

// ListEnabledBots connector 组装用：全部启用中的集成。
func (m *Memory) ListEnabledBots(_ context.Context) ([]BotRec, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []BotRec{}
	for _, b := range m.BotIntegrations {
		if b.Enabled {
			out = append(out, b)
		}
	}
	return out, nil
}

func (p *Postgres) ListEnabledBots(ctx context.Context) ([]BotRec, error) {
	rows, err := p.Pool.Query(ctx, `SELECT `+botCols+` FROM "BotIntegration" WHERE enabled=true`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []BotRec{}
	for rows.Next() {
		var b BotRec
		if err := rows.Scan(&b.ID, &b.WorkspaceID, &b.Provider, &b.Label, &b.PushEvents, &b.PushSchedule, &b.AllowCommands, &b.SecretsEnc, &b.WebhookURL, &b.InboundKey, &b.AgentTemplateID, &b.Enabled); err == nil {
			out = append(out, b)
		}
	}
	return out, rows.Err()
}
