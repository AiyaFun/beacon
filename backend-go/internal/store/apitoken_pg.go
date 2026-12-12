package store

import "context"

func (p *Postgres) ListApiTokens(ctx context.Context, memberID string) ([]ApiTokenRow, error) {
	rows, err := p.Pool.Query(ctx, `SELECT id,label,token,"createdAt","lastUsedAt" FROM "ApiToken" WHERE "memberId"=$1 AND "revokedAt" IS NULL ORDER BY "createdAt" DESC`, memberID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ApiTokenRow
	for rows.Next() {
		var r ApiTokenRow
		var tok string
		if err := rows.Scan(&r.ID, &r.Label, &tok, &r.CreatedAt, &r.LastUsedAt); err != nil {
			return nil, err
		}
		if len(tok) > 12 {
			tok = tok[:12]
		}
		r.Prefix = tok + "…"
		out = append(out, r)
	}
	return out, rows.Err()
}

func (p *Postgres) IssueApiToken(ctx context.Context, memberID, label, token string) (string, error) {
	id := newCUIDish()
	_, err := p.Pool.Exec(ctx, `INSERT INTO "ApiToken"(id,token,"memberId",label) VALUES($1,$2,$3,$4)`, id, token, memberID, label)
	return id, err
}

func (p *Postgres) RevokeApiToken(ctx context.Context, memberID, id string) (bool, error) {
	tag, err := p.Pool.Exec(ctx, `UPDATE "ApiToken" SET "revokedAt"=now() WHERE id=$1 AND "memberId"=$2 AND "revokedAt" IS NULL`, id, memberID)
	return tag.RowsAffected() > 0, err
}
