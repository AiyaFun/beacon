package store

// BrowserOpSession 状态面（纯 Go 收尾轮3-2）：对位 lib/browser-op/session.ts。
// 安全语义逐条同 TS：同人只一条活会话（新顶旧）、一步一发不排队、取走即清空、
// 页面 180 秒不轮询即作废、步数上限 40、日志只留最近 60 条。

import (
	"context"
	"encoding/json"
	"time"
)

const (
	OpSessionIdleSeconds = 180
	MaxOpSteps           = 40
)

type OpSessionRec struct {
	ID, WorkspaceID, CreatedBy, Origin, Status string
	PendingStep, StepResult, AwaitConfirm      string // JSON 原文，空=无
	HasPending, HasResult, HasAwait            bool
	Steps                                      int
	LastSeenAt                                 time.Time
	Log                                        string
	CreatedAt                                  time.Time
}

type OpSessionStore interface {
	StartOpSession(ctx context.Context, workspaceID, memberID, origin string) (string, error)
	ActiveOpSession(ctx context.Context, workspaceID, memberID string) (*OpSessionRec, error)
	GetOpSession(ctx context.Context, id string) (*OpSessionRec, error)
	PushOpStep(ctx context.Context, id, stepJSON string) (string, error) // 返回 "" 成功，否则人话错误
	TakeOpStep(ctx context.Context, id string) (string, error)
	PutOpResult(ctx context.Context, id, resultJSON, awaitJSON, logEntryJSON string) error
	TakeOpResult(ctx context.Context, id string) (string, error)
	EndOpSession(ctx context.Context, id, status, logEntryJSON string) error
}

func OpIsAlive(s *OpSessionRec, now time.Time) bool {
	return s != nil && s.Status == "active" && now.Sub(s.LastSeenAt) < OpSessionIdleSeconds*time.Second
}

func opAppendLog(logJSON, entryJSON string) string {
	var log []json.RawMessage
	_ = json.Unmarshal([]byte(logJSON), &log)
	log = append(log, json.RawMessage(entryJSON))
	if len(log) > 60 {
		log = log[len(log)-60:]
	}
	b, _ := json.Marshal(log)
	return string(b)
}

const opCols = `id,"workspaceId","createdBy",origin,status,"pendingStep","stepResult","awaitConfirm",steps,"lastSeenAt",log,"createdAt"`

func scanOp(row interface{ Scan(...any) error }) (*OpSessionRec, error) {
	var s OpSessionRec
	var pending, result, await *string
	if err := row.Scan(&s.ID, &s.WorkspaceID, &s.CreatedBy, &s.Origin, &s.Status, &pending, &result, &await, &s.Steps, &s.LastSeenAt, &s.Log, &s.CreatedAt); err != nil {
		return nil, nil
	}
	if pending != nil {
		s.PendingStep, s.HasPending = *pending, true
	}
	if result != nil {
		s.StepResult, s.HasResult = *result, true
	}
	if await != nil {
		s.AwaitConfirm, s.HasAwait = *await, true
	}
	return &s, nil
}

func (p *Postgres) StartOpSession(ctx context.Context, workspaceID, memberID, origin string) (string, error) {
	if _, err := p.Pool.Exec(ctx, `UPDATE "BrowserOpSession" SET status='superseded' WHERE "workspaceId"=$1 AND "createdBy"=$2 AND status='active'`, workspaceID, memberID); err != nil {
		return "", err
	}
	log := `[{"at":"` + time.Now().UTC().Format("2006-01-02T15:04:05.000Z") + `","what":"开始操作 ` + origin + `","ok":true}]`
	id := newCUIDish()
	_, err := p.Pool.Exec(ctx, `INSERT INTO "BrowserOpSession"(id,"workspaceId","createdBy",origin,log) VALUES($1,$2,$3,$4,$5)`, id, workspaceID, memberID, origin, log)
	return id, err
}

func (p *Postgres) ActiveOpSession(ctx context.Context, workspaceID, memberID string) (*OpSessionRec, error) {
	cut := time.Now().Add(-OpSessionIdleSeconds * time.Second)
	return scanOp(p.Pool.QueryRow(ctx, `SELECT `+opCols+` FROM "BrowserOpSession" WHERE "workspaceId"=$1 AND "createdBy"=$2 AND status='active' AND "lastSeenAt">$3 ORDER BY "createdAt" DESC LIMIT 1`, workspaceID, memberID, cut))
}

func (p *Postgres) GetOpSession(ctx context.Context, id string) (*OpSessionRec, error) {
	return scanOp(p.Pool.QueryRow(ctx, `SELECT `+opCols+` FROM "BrowserOpSession" WHERE id=$1`, id))
}

func (p *Postgres) PushOpStep(ctx context.Context, id, stepJSON string) (string, error) {
	s, err := p.GetOpSession(ctx, id)
	if err != nil || s == nil {
		return "这条操作会话不存在", err
	}
	if !OpIsAlive(s, time.Now()) {
		if s.Status != "active" {
			if s.Status == "aborted" {
				return "这条操作会话已经被你中止了", nil
			}
			return "这条操作会话已经结束了", nil
		}
		return "烽火台页面已经关掉或切走了，操作通道断了——这条路只在你看着的时候有效。回到烽火台页面再让我继续。", nil
	}
	if s.Steps >= MaxOpSteps {
		return "这次操作已经走了 40 步还没完成，先停下来。把要做的事说得更具体一点，或者你自己接手。", nil
	}
	if s.HasPending {
		return "上一步还没执行完", nil
	}
	_, err = p.Pool.Exec(ctx, `UPDATE "BrowserOpSession" SET "pendingStep"=$2,"stepResult"=NULL,steps=steps+1 WHERE id=$1`, id, stepJSON)
	return "", err
}

func (p *Postgres) TakeOpStep(ctx context.Context, id string) (string, error) {
	s, err := p.GetOpSession(ctx, id)
	if err != nil || s == nil {
		return "", err
	}
	if s.HasPending {
		_, err = p.Pool.Exec(ctx, `UPDATE "BrowserOpSession" SET "lastSeenAt"=now(),"pendingStep"=NULL WHERE id=$1`, id)
		return s.PendingStep, err
	}
	_, err = p.Pool.Exec(ctx, `UPDATE "BrowserOpSession" SET "lastSeenAt"=now() WHERE id=$1`, id)
	return "", err
}

func (p *Postgres) PutOpResult(ctx context.Context, id, resultJSON, awaitJSON, logEntryJSON string) error {
	s, err := p.GetOpSession(ctx, id)
	if err != nil || s == nil {
		return err
	}
	var await any
	if awaitJSON != "" {
		await = awaitJSON
	}
	_, err = p.Pool.Exec(ctx, `UPDATE "BrowserOpSession" SET "stepResult"=$2,"lastSeenAt"=now(),"awaitConfirm"=$3,log=$4 WHERE id=$1`, id, resultJSON, await, opAppendLog(s.Log, logEntryJSON))
	return err
}

func (p *Postgres) TakeOpResult(ctx context.Context, id string) (string, error) {
	s, err := p.GetOpSession(ctx, id)
	if err != nil || s == nil || !s.HasResult {
		return "", err
	}
	_, err = p.Pool.Exec(ctx, `UPDATE "BrowserOpSession" SET "stepResult"=NULL WHERE id=$1`, id)
	return s.StepResult, err
}

func (p *Postgres) EndOpSession(ctx context.Context, id, status, logEntryJSON string) error {
	s, err := p.GetOpSession(ctx, id)
	if err != nil || s == nil {
		return err
	}
	_, err = p.Pool.Exec(ctx, `UPDATE "BrowserOpSession" SET status=$2,"pendingStep"=NULL,"awaitConfirm"=NULL,log=$3 WHERE id=$1`, id, status, opAppendLog(s.Log, logEntryJSON))
	return err
}

// ── Memory 实现 ──

func (m *Memory) opInit() {
	if m.opSessions == nil {
		m.opSessions = map[string]*OpSessionRec{}
	}
}

func (m *Memory) StartOpSession(_ context.Context, workspaceID, memberID, origin string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.opInit()
	for _, s := range m.opSessions {
		if s.WorkspaceID == workspaceID && s.CreatedBy == memberID && s.Status == "active" {
			s.Status = "superseded"
		}
	}
	id := newCUIDish()
	m.opSessions[id] = &OpSessionRec{ID: id, WorkspaceID: workspaceID, CreatedBy: memberID, Origin: origin, Status: "active", LastSeenAt: time.Now(), Log: "[]", CreatedAt: time.Now()}
	return id, nil
}

func (m *Memory) ActiveOpSession(_ context.Context, workspaceID, memberID string) (*OpSessionRec, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.opInit()
	var best *OpSessionRec
	for _, s := range m.opSessions {
		if s.WorkspaceID == workspaceID && s.CreatedBy == memberID && OpIsAlive(s, time.Now()) {
			if best == nil || s.CreatedAt.After(best.CreatedAt) {
				best = s
			}
		}
	}
	return best, nil
}

func (m *Memory) GetOpSession(_ context.Context, id string) (*OpSessionRec, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.opInit()
	if s, ok := m.opSessions[id]; ok {
		cp := *s
		return &cp, nil
	}
	return nil, nil
}

func (m *Memory) PushOpStep(ctx context.Context, id, stepJSON string) (string, error) {
	s, err := m.GetOpSession(ctx, id)
	if err != nil || s == nil {
		return "这条操作会话不存在", err
	}
	if !OpIsAlive(s, time.Now()) {
		return "烽火台页面已经关掉或切走了，操作通道断了", nil
	}
	if s.Steps >= MaxOpSteps {
		return "这次操作已经走了 40 步还没完成，先停下来", nil
	}
	if s.HasPending {
		return "上一步还没执行完", nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	rec := m.opSessions[id]
	rec.PendingStep, rec.HasPending, rec.StepResult, rec.HasResult = stepJSON, true, "", false
	rec.Steps++
	return "", nil
}

func (m *Memory) TakeOpStep(ctx context.Context, id string) (string, error) {
	s, err := m.GetOpSession(ctx, id)
	if err != nil || s == nil {
		return "", err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	rec := m.opSessions[id]
	rec.LastSeenAt = time.Now()
	if rec.HasPending {
		rec.PendingStep, rec.HasPending = "", false
		return s.PendingStep, nil
	}
	return "", nil
}

func (m *Memory) PutOpResult(ctx context.Context, id, resultJSON, awaitJSON, logEntryJSON string) error {
	s, err := m.GetOpSession(ctx, id)
	if err != nil || s == nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	rec := m.opSessions[id]
	rec.StepResult, rec.HasResult = resultJSON, true
	rec.AwaitConfirm, rec.HasAwait = awaitJSON, awaitJSON != ""
	rec.LastSeenAt = time.Now()
	rec.Log = opAppendLog(rec.Log, logEntryJSON)
	return nil
}

func (m *Memory) TakeOpResult(ctx context.Context, id string) (string, error) {
	s, err := m.GetOpSession(ctx, id)
	if err != nil || s == nil || !s.HasResult {
		return "", err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.opSessions[id].StepResult, m.opSessions[id].HasResult = "", false
	return s.StepResult, nil
}

func (m *Memory) EndOpSession(ctx context.Context, id, status, logEntryJSON string) error {
	s, err := m.GetOpSession(ctx, id)
	if err != nil || s == nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	rec := m.opSessions[id]
	rec.Status = status
	rec.PendingStep, rec.HasPending, rec.AwaitConfirm, rec.HasAwait = "", false, "", false
	rec.Log = opAppendLog(rec.Log, logEntryJSON)
	return nil
}
