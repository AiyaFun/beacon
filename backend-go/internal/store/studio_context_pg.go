package store

import "context"

const studioTopicCols = `id,title,angle,COALESCE("angleShape",''),COALESCE(rationale,''),COALESCE(evidence,''),COALESCE("windowHint",''),scores,"sourceType","sourceRef",state,"totalScore","createdAt"`

func scanStudioTopic(row interface{ Scan(...any) error }) (*StudioTopicRow, error) {
	var r StudioTopicRow
	if err := row.Scan(&r.ID, &r.Title, &r.Angle, &r.AngleShape, &r.Rationale, &r.Evidence, &r.WindowHint, &r.Scores, &r.SourceType, &r.SourceRef, &r.State, &r.TotalScore, &r.CreatedAt); err != nil {
		return nil, nil
	}
	return &r, nil
}

func (p *Postgres) AccountForStudio(ctx context.Context, accountID string) (*StudioAccountRow, error) {
	var r StudioAccountRow
	err := p.Pool.QueryRow(ctx, `SELECT id,COALESCE("personaCard",'{}'),COALESCE("styleFingerprint",'{}') FROM "CreatorAccount" WHERE id=$1`, accountID).Scan(&r.ID, &r.PersonaCard, &r.StyleFingerprint)
	if err != nil {
		return nil, nil
	}
	return &r, nil
}

func (p *Postgres) DraftTopicForStudio(ctx context.Context, accountID, draftID string) (*AgentDraftRow, *StudioTopicRow, error) {
	draft, err := scanAgentDraft(p.Pool.QueryRow(ctx, `SELECT `+agentDraftCols+` FROM "Draft" d WHERE d.id=$1 AND d."accountId"=$2`, draftID, accountID))
	if err != nil || draft == nil {
		return nil, nil, err
	}
	if draft.TopicID == nil {
		return draft, nil, nil
	}
	topic, err := scanStudioTopic(p.Pool.QueryRow(ctx, `SELECT `+studioTopicCols+` FROM "TopicIdea" WHERE id=$1`, *draft.TopicID))
	return draft, topic, err
}

func (p *Postgres) TopicForStudio(ctx context.Context, accountID, topicID string) (*StudioTopicRow, error) {
	return scanStudioTopic(p.Pool.QueryRow(ctx, `SELECT `+studioTopicCols+` FROM "TopicIdea" WHERE id=$1 AND "accountId"=$2 AND state IN ('drafting','accepted','recommended')`, topicID, accountID))
}

func (p *Postgres) BestTopicForStudio(ctx context.Context, accountID string) (*StudioTopicRow, error) {
	return scanStudioTopic(p.Pool.QueryRow(ctx, `SELECT `+studioTopicCols+` FROM "TopicIdea" WHERE "accountId"=$1 AND state IN ('accepted','drafting','recommended') ORDER BY "totalScore" DESC,"createdAt" DESC LIMIT 1`, accountID))
}

func (p *Postgres) CreateDraftForTopic(ctx context.Context, accountID, topicID, title, platform string) (string, error) {
	id := agentStepID()
	tx, err := p.Pool.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `INSERT INTO "Draft" (id,"accountId","topicId",title,platform,status) VALUES ($1,$2,$3,$4,$5,'editing')`, id, accountID, topicID, title, platform); err != nil {
		return "", err
	}
	if _, err := tx.Exec(ctx, `UPDATE "TopicIdea" SET state='drafting' WHERE id=$1`, topicID); err != nil {
		return "", err
	}
	if err := tx.Commit(ctx); err != nil {
		return "", err
	}
	return id, nil
}

func (p *Postgres) AdvisorOpinionForStudio(ctx context.Context, id string) (string, string, string, bool, error) {
	var name, suggestion, rationale string
	err := p.Pool.QueryRow(ctx, `SELECT "personaName",suggestion,COALESCE(rationale,'') FROM "AdvisorOpinion" WHERE id=$1`, id).Scan(&name, &suggestion, &rationale)
	if err != nil {
		return "", "", "", false, nil
	}
	return name, suggestion, rationale, true, nil
}
