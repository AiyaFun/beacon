package store

import "context"

// BotByID 按集成 id 直查（PlatformSender 组装用；BotGet 的无 workspace 版）。
func (m *Memory) BotByID(_ context.Context, id string) (*BotRec, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, b := range m.BotIntegrations {
		if b.ID == id {
			c := b
			return &c, nil
		}
	}
	return nil, nil
}

func (p *Postgres) BotByID(ctx context.Context, id string) (*BotRec, error) {
	return p.scanBot(ctx, `SELECT `+botCols+` FROM "BotIntegration" WHERE id=$1`, id)
}
