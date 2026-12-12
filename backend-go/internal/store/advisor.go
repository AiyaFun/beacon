package store

// 智囊团会诊（轮16 组1）：人物卡/场次/意见三表读写，对位 lib/advisor/panel.ts 与 advisor/actions.ts。
// 内置 12 人物（5 受众 + 7 专家）首次使用落库；权重公式对位 weight.ts（采纳 +0.12/否决 -0.08、
// 数据校准 ±封顶 0.3、唱反调与合规豁免降权下限 1、全局钳 0.3–2.0）。

import (
	"context"
	"encoding/json"
	"sort"
	"time"
)

type AdvisorPersonaRow struct {
	ID, Key, Name, Role, Emoji, Stance, Source string
	Focus                                      []string
	Enabled                                    bool
	Weight                                     float64
	AdoptedCount, RejectedCount                int
	LearnedNotes                               string // JSON [{verdict,text,at}]
}

type AdvisorSessionRow struct {
	ID, Trigger, Status string
	TopicSeed, DraftRef *string
	Summary             *string
	CreatedAt           time.Time
}

type AdvisorOpinionFull struct {
	ID, SessionID, PersonaKey, PersonaName, PersonaRole, Stance, Suggestion string
	Rationale                                                               *string
	Adopted                                                                 *bool
	CreatedAt                                                               time.Time
}

type AdvisorMetricRow struct {
	Metrics, Platform string
	FromRecommend     bool
}

type AdvisorStore interface {
	AdvisorPersonas(ctx context.Context, accountID string) ([]AdvisorPersonaRow, error)
	AdvisorPersonaCreate(ctx context.Context, accountID string, row AdvisorPersonaRow) (string, error)
	AdvisorPersonaUpdateFields(ctx context.Context, accountID, id, name, role, emoji, stance, focusJSON string) (bool, error)
	AdvisorPersonaSetEnabled(ctx context.Context, accountID, id string, enabled bool) (bool, error)
	AdvisorPersonaDelete(ctx context.Context, accountID, id string) (bool, error)
	AdvisorPersonaLearning(ctx context.Context, accountID, key string, adoptedCount, rejectedCount int, weight float64, notesJSON string) (bool, error)
	AdvisorLatestSession(ctx context.Context, accountID string) (*AdvisorSessionRow, []AdvisorOpinionFull, error)
	AdvisorSessionCreate(ctx context.Context, accountID, trigger string, seed, draftRef *string, summary string, opinions []AdvisorOpinionFull) (string, error)
	AdvisorOpinionLookup(ctx context.Context, accountID, opinionID string) (*AdvisorOpinionFull, *string, error)
	AdvisorOpinionSetAdopted(ctx context.Context, opinionID string, adopted bool) error
	AdvisorAdoptedForDraft(ctx context.Context, accountID, draftID string, take int) ([]AdvisorOpinionFull, error)
	AdvisorHealthInputs(ctx context.Context, accountID string) ([]AdvisorMetricRow, []AdvisorMetricRow, error)
	AdvisorRecentSessions(ctx context.Context, accountID string, take int) ([]AdvisorRecentSession, error)
	AdvisorTriggerInputs(ctx context.Context, accountID string) (rejected, accepted, published int, err error)
	AdvisorTopicUpsert(ctx context.Context, accountID, opinionID, title, angle, rationale, scoresJSON string, totalScore int, mocked, degraded bool) (created bool, err error)
	AdvisorTopicSetState(ctx context.Context, accountID, opinionID, state string, rejectReason *string) (int, error)
}

// BuiltinAdvisorPanel 内置 12 人物，逐字对位 panel.ts AUDIENCE_PANEL + EXPERT_PANEL。
var BuiltinAdvisorPanel = []AdvisorPersonaRow{
	{Key: "audience_core_fan", Name: "铁粉阿May", Role: "audience", Emoji: "🙋‍♀️", Stance: "关注你很久了，只认你亲测过、能照抄的干货，套话一出现就划走", Focus: []string{"是不是我等很久的选题", "有没有独家细节", "值不值得收藏"}, Source: "builtin", Enabled: true, Weight: 1},
	{Key: "audience_new_fan", Name: "路过的新粉", Role: "audience", Emoji: "👀", Stance: "第一次刷到你，凭这一条决定要不要点关注", Focus: []string{"前3秒抓不抓人", "看完想不想关注", "和别人有啥不一样"}, Source: "builtin", Enabled: true, Weight: 1},
	{Key: "audience_churn_fan", Name: "有点腻的老粉", Role: "audience", Emoji: "😪", Stance: "你的套路我都熟了，再重复同一招我就取关", Focus: []string{"是不是又是老一套", "有没有新鲜感", "会不会审美疲劳"}, Source: "builtin", Enabled: true, Weight: 1},
	{Key: "audience_passerby", Name: "算法路人", Role: "audience", Emoji: "🛑", Stance: "完全不认识你，推荐流里三秒决定去留", Focus: []string{"封面标题够不够勾", "内容形态适不适合这个平台", "会不会立刻划走"}, Source: "builtin", Enabled: true, Weight: 1},
	{Key: "audience_buyer", Name: "准付费学员", Role: "audience", Emoji: "💳", Stance: "焦虑但谨慎，看完会盘算这内容值不值得为它花钱", Focus: []string{"能不能解决我的具体问题", "有没有让我信任你的证据", "看完想不想进一步付费"}, Source: "builtin", Enabled: true, Weight: 1},
	{Key: "expert_algo_officer", Name: "平台算法运营官", Role: "expert", Emoji: "📊", Stance: "一切服从平台分发逻辑，完播率与互动是硬指标", Focus: []string{"选题在目标平台吃不吃流量红利", "标题封面怎么配", "前3秒钩子设计"}, Source: "builtin", Enabled: true, Weight: 1},
	{Key: "expert_deconstructor", Name: "爆款拆解师", Role: "expert", Emoji: "🔍", Stance: "所有爆款都有结构，能套上验证过的钩子才敢做", Focus: []string{"同赛道爆款结构", "能不能复用验证过的选题公式", "钩子够不够硬"}, Source: "builtin", Enabled: true, Weight: 1},
	{Key: "expert_contrarian", Name: "逆向唱反调者", Role: "expert", Emoji: "😈", Stance: "大家都说好时我必须泼冷水，找出每个方向最大的失败风险", Focus: []string{"这个选题为什么会翻车", "是不是伪热点", "会不会追风踩空"}, Source: "builtin", Enabled: true, Weight: 1},
	{Key: "expert_monetization", Name: "变现顾问", Role: "expert", Emoji: "💰", Stance: "内容要服务于变现路径，离钱太远的选题不值得投入", Focus: []string{"能不能自然埋转化钩子", "和商业目标的链路", "能否沉淀成付费产品"}, Source: "builtin", Enabled: true, Weight: 1},
	{Key: "expert_compliance", Name: "合规审查员", Role: "expert", Emoji: "🛡️", Stance: "红线一步都不能踩，宁可保守也不冒险", Focus: []string{"有没有触碰法律/平台红线", "灰区表述提示", "哪个平台能发哪个不能"}, Source: "builtin", Enabled: true, Weight: 1},
	{Key: "expert_data_analyst", Name: "数据分析师", Role: "expert", Emoji: "📈", Stance: "不看感觉只看数据，用你的历史绩效说话", Focus: []string{"哪类内容在涨", "这个方向与历史绩效的匹配度", "数据支不支持"}, Source: "builtin", Enabled: true, Weight: 1},
	{Key: "expert_competitor", Name: "竞对操盘手", Role: "expert", Emoji: "♟️", Stance: "如果我是你的头部竞对，我最怕你打哪个差异化空缺", Focus: []string{"竞对已占据的角度", "空白的差异化空间", "怎么反打对手"}, Source: "builtin", Enabled: true, Weight: 1},
}

func focusJSON(f []string) string {
	if f == nil {
		f = []string{}
	}
	b, _ := json.Marshal(f)
	return string(b)
}

const advisorPersonaCols = `id,key,name,role,emoji,stance,focus,source,enabled,weight,"adoptedCount","rejectedCount","learnedNotes"`

func scanAdvisorPersona(scan func(...any) error) (AdvisorPersonaRow, error) {
	var r AdvisorPersonaRow
	var focus string
	err := scan(&r.ID, &r.Key, &r.Name, &r.Role, &r.Emoji, &r.Stance, &focus, &r.Source, &r.Enabled, &r.Weight, &r.AdoptedCount, &r.RejectedCount, &r.LearnedNotes)
	if err == nil {
		_ = json.Unmarshal([]byte(focus), &r.Focus)
		if r.Focus == nil {
			r.Focus = []string{}
		}
	}
	return r, err
}

func (p *Postgres) AdvisorPersonas(ctx context.Context, accountID string) ([]AdvisorPersonaRow, error) {
	rows, err := p.Pool.Query(ctx, `SELECT `+advisorPersonaCols+` FROM "AdvisorPersona" WHERE "accountId"=$1 ORDER BY weight DESC, "createdAt" ASC`, accountID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AdvisorPersonaRow{}
	for rows.Next() {
		r, err := scanAdvisorPersona(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (p *Postgres) AdvisorPersonaCreate(ctx context.Context, accountID string, row AdvisorPersonaRow) (string, error) {
	id := newCUIDish()
	notes := row.LearnedNotes
	if notes == "" {
		notes = "[]"
	}
	_, err := p.Pool.Exec(ctx, `INSERT INTO "AdvisorPersona"(id,"accountId",key,name,role,emoji,stance,focus,source,enabled,weight,"adoptedCount","rejectedCount","learnedNotes") VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14)`,
		id, accountID, row.Key, row.Name, row.Role, row.Emoji, row.Stance, focusJSON(row.Focus), row.Source, row.Enabled, row.Weight, row.AdoptedCount, row.RejectedCount, notes)
	return id, err
}

func (p *Postgres) AdvisorPersonaUpdateFields(ctx context.Context, accountID, id, name, role, emoji, stance, focusJSON string) (bool, error) {
	tag, err := p.Pool.Exec(ctx, `UPDATE "AdvisorPersona" SET name=$3,role=$4,emoji=$5,stance=$6,focus=$7,"updatedAt"=now() WHERE id=$1 AND "accountId"=$2`, id, accountID, name, role, emoji, stance, focusJSON)
	return tag.RowsAffected() > 0, err
}

func (p *Postgres) AdvisorPersonaSetEnabled(ctx context.Context, accountID, id string, enabled bool) (bool, error) {
	tag, err := p.Pool.Exec(ctx, `UPDATE "AdvisorPersona" SET enabled=$3,"updatedAt"=now() WHERE id=$1 AND "accountId"=$2`, id, accountID, enabled)
	return tag.RowsAffected() > 0, err
}

func (p *Postgres) AdvisorPersonaDelete(ctx context.Context, accountID, id string) (bool, error) {
	tag, err := p.Pool.Exec(ctx, `DELETE FROM "AdvisorPersona" WHERE id=$1 AND "accountId"=$2`, id, accountID)
	return tag.RowsAffected() > 0, err
}

func (p *Postgres) AdvisorPersonaLearning(ctx context.Context, accountID, key string, adoptedCount, rejectedCount int, weight float64, notesJSON string) (bool, error) {
	tag, err := p.Pool.Exec(ctx, `UPDATE "AdvisorPersona" SET "adoptedCount"=$3,"rejectedCount"=$4,weight=$5,"learnedNotes"=$6,"updatedAt"=now() WHERE "accountId"=$1 AND key=$2`, accountID, key, adoptedCount, rejectedCount, weight, notesJSON)
	return tag.RowsAffected() > 0, err
}

const advisorSessionCols = `id,trigger,"topicSeed","draftRef",status,summary,"createdAt"`
const advisorOpinionCols = `id,"sessionId","personaKey","personaName","personaRole",stance,suggestion,rationale,adopted,"createdAt"`

func (p *Postgres) AdvisorLatestSession(ctx context.Context, accountID string) (*AdvisorSessionRow, []AdvisorOpinionFull, error) {
	var s AdvisorSessionRow
	err := p.Pool.QueryRow(ctx, `SELECT `+advisorSessionCols+` FROM "AdvisorSession" WHERE "accountId"=$1 ORDER BY "createdAt" DESC LIMIT 1`, accountID).Scan(&s.ID, &s.Trigger, &s.TopicSeed, &s.DraftRef, &s.Status, &s.Summary, &s.CreatedAt)
	if err != nil {
		return nil, nil, nil
	}
	rows, err := p.Pool.Query(ctx, `SELECT `+advisorOpinionCols+` FROM "AdvisorOpinion" WHERE "sessionId"=$1 ORDER BY "createdAt" ASC`, s.ID)
	if err != nil {
		return &s, nil, err
	}
	defer rows.Close()
	out := []AdvisorOpinionFull{}
	for rows.Next() {
		var o AdvisorOpinionFull
		if err := rows.Scan(&o.ID, &o.SessionID, &o.PersonaKey, &o.PersonaName, &o.PersonaRole, &o.Stance, &o.Suggestion, &o.Rationale, &o.Adopted, &o.CreatedAt); err != nil {
			return &s, nil, err
		}
		out = append(out, o)
	}
	return &s, out, rows.Err()
}

func (p *Postgres) AdvisorSessionCreate(ctx context.Context, accountID, trigger string, seed, draftRef *string, summary string, opinions []AdvisorOpinionFull) (string, error) {
	id := newCUIDish()
	var sid string
	err := p.inTx(ctx, func(exec func(context.Context, string, ...any) error) error {
		if err := exec(ctx, `INSERT INTO "AdvisorSession"(id,"accountId",trigger,"topicSeed","draftRef",status,summary) VALUES($1,$2,$3,$4,$5,'done',$6)`, id, accountID, trigger, seed, draftRef, summary); err != nil {
			return err
		}
		sid = id
		for _, o := range opinions {
			if err := exec(ctx, `INSERT INTO "AdvisorOpinion"(id,"sessionId","personaKey","personaName","personaRole",stance,suggestion,rationale) VALUES($1,$2,$3,$4,$5,$6,$7,$8)`, newCUIDish(), id, o.PersonaKey, o.PersonaName, o.PersonaRole, o.Stance, o.Suggestion, o.Rationale); err != nil {
				return err
			}
		}
		return nil
	})
	return sid, err
}

func (p *Postgres) AdvisorOpinionLookup(ctx context.Context, accountID, opinionID string) (*AdvisorOpinionFull, *string, error) {
	var o AdvisorOpinionFull
	var draftRef *string
	err := p.Pool.QueryRow(ctx, `SELECT `+advisorOpinionCols+`, s."draftRef" FROM "AdvisorOpinion" o JOIN "AdvisorSession" s ON s.id=o."sessionId" WHERE o.id=$1 AND s."accountId"=$2`, opinionID, accountID).Scan(&o.ID, &o.SessionID, &o.PersonaKey, &o.PersonaName, &o.PersonaRole, &o.Stance, &o.Suggestion, &o.Rationale, &o.Adopted, &o.CreatedAt, &draftRef)
	if err != nil {
		return nil, nil, nil
	}
	return &o, draftRef, nil
}

func (p *Postgres) AdvisorOpinionSetAdopted(ctx context.Context, opinionID string, adopted bool) error {
	_, err := p.Pool.Exec(ctx, `UPDATE "AdvisorOpinion" SET adopted=$2 WHERE id=$1`, opinionID, adopted)
	return err
}

func (p *Postgres) AdvisorAdoptedForDraft(ctx context.Context, accountID, draftID string, take int) ([]AdvisorOpinionFull, error) {
	rows, err := p.Pool.Query(ctx, `SELECT `+advisorOpinionCols+` FROM "AdvisorOpinion" o JOIN "AdvisorSession" s ON s.id=o."sessionId" WHERE o.adopted=true AND s."accountId"=$1 AND s."draftRef"=$2 ORDER BY o."createdAt" ASC LIMIT $3`, accountID, draftID, take)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AdvisorOpinionFull{}
	for rows.Next() {
		var o AdvisorOpinionFull
		if err := rows.Scan(&o.ID, &o.SessionID, &o.PersonaKey, &o.PersonaName, &o.PersonaRole, &o.Stance, &o.Suggestion, &o.Rationale, &o.Adopted, &o.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

func (p *Postgres) AdvisorHealthInputs(ctx context.Context, accountID string) ([]AdvisorMetricRow, []AdvisorMetricRow, error) {
	var posts []AdvisorMetricRow
	rows, err := p.Pool.Query(ctx, `SELECT COALESCE(metrics::text,'{}'),COALESCE(platform,'') FROM "OwnPost" WHERE "accountId"=$1`, accountID)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var r AdvisorMetricRow
		if err := rows.Scan(&r.Metrics, &r.Platform); err != nil {
			return nil, nil, err
		}
		posts = append(posts, r)
	}
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	rows2, err := p.Pool.Query(ctx, `SELECT COALESCE(metrics::text,'{}'),COALESCE(platform,''),COALESCE("fromRecommend",false) FROM "PublishRecord" WHERE "accountId"=$1`, accountID)
	if err != nil {
		return posts, nil, err
	}
	defer rows2.Close()
	var records []AdvisorMetricRow
	for rows2.Next() {
		var r AdvisorMetricRow
		if err := rows2.Scan(&r.Metrics, &r.Platform, &r.FromRecommend); err != nil {
			return posts, nil, err
		}
		records = append(records, r)
	}
	return posts, records, rows2.Err()
}

func (p *Postgres) AdvisorTriggerInputs(ctx context.Context, accountID string) (rejected, accepted, published int, err error) {
	since := time.Now().Add(-14 * 24 * time.Hour)
	_ = p.Pool.QueryRow(ctx, `SELECT count(*) FROM "TopicIdea" WHERE "accountId"=$1 AND state='rejected' AND "createdAt">=$2`, accountID, since).Scan(&rejected)
	_ = p.Pool.QueryRow(ctx, `SELECT count(*) FROM "TopicIdea" WHERE "accountId"=$1 AND state IN ('accepted','drafting') AND "createdAt">=$2`, accountID, since).Scan(&accepted)
	_ = p.Pool.QueryRow(ctx, `SELECT count(*) FROM "PublishRecord" WHERE "accountId"=$1`, accountID).Scan(&published)
	return rejected, accepted, published, nil
}

func (p *Postgres) AdvisorTopicUpsert(ctx context.Context, accountID, opinionID, title, angle, rationale, scoresJSON string, totalScore int, mocked, degraded bool) (bool, error) {
	var n int
	_ = p.Pool.QueryRow(ctx, `SELECT count(*) FROM "TopicIdea" WHERE "accountId"=$1 AND "sourceType"='advisor' AND "sourceRef"=$2`, accountID, opinionID).Scan(&n)
	if n > 0 {
		_, err := p.Pool.Exec(ctx, `UPDATE "TopicIdea" SET state='accepted',"rejectReason"=NULL WHERE "accountId"=$1 AND "sourceType"='advisor' AND "sourceRef"=$2`, accountID, opinionID)
		return false, err
	}
	_, err := p.Pool.Exec(ctx, `INSERT INTO "TopicIdea"(id,"accountId",title,angle,rationale,scores,"totalScore","sourceType","sourceRef",queue,state,mocked,degraded) VALUES($1,$2,$3,$4,$5,$6,$7,'advisor',$8,'today','accepted',$9,$10)`, newCUIDish(), accountID, title, angle, rationale, scoresJSON, totalScore, opinionID, mocked, degraded)
	return err == nil, err
}

func (p *Postgres) AdvisorTopicSetState(ctx context.Context, accountID, opinionID, state string, rejectReason *string) (int, error) {
	tag, err := p.Pool.Exec(ctx, `UPDATE "TopicIdea" SET state=$3,"rejectReason"=$4 WHERE "accountId"=$1 AND "sourceType"='advisor' AND "sourceRef"=$2`, accountID, opinionID, state, rejectReason)
	return int(tag.RowsAffected()), err
}

// ── Memory ──

func (m *Memory) advisorPersonasLocked(accountID string) []AdvisorPersonaRow {
	var out []AdvisorPersonaRow
	for _, s := range m.AdvisorPersonasSeed {
		if s.AccountID == accountID {
			out = append(out, s.Row)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Weight > out[j].Weight })
	return out
}

func (m *Memory) AdvisorPersonas(_ context.Context, accountID string) ([]AdvisorPersonaRow, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.advisorPersonasLocked(accountID), nil
}

func (m *Memory) AdvisorPersonaCreate(_ context.Context, accountID string, row AdvisorPersonaRow) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	row.ID = newCUIDish()
	if row.LearnedNotes == "" {
		row.LearnedNotes = "[]"
	}
	m.AdvisorPersonasSeed = append(m.AdvisorPersonasSeed, struct {
		AccountID string
		Row       AdvisorPersonaRow
	}{accountID, row})
	return row.ID, nil
}

func (m *Memory) AdvisorPersonaUpdateFields(_ context.Context, accountID, id, name, role, emoji, stance, focusJSON string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, s := range m.AdvisorPersonasSeed {
		if s.Row.ID == id && s.AccountID == accountID {
			m.AdvisorPersonasSeed[i].Row.Name = name
			m.AdvisorPersonasSeed[i].Row.Role = role
			m.AdvisorPersonasSeed[i].Row.Emoji = emoji
			m.AdvisorPersonasSeed[i].Row.Stance = stance
			_ = json.Unmarshal([]byte(focusJSON), &m.AdvisorPersonasSeed[i].Row.Focus)
			return true, nil
		}
	}
	return false, nil
}

func (m *Memory) AdvisorPersonaSetEnabled(_ context.Context, accountID, id string, enabled bool) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, s := range m.AdvisorPersonasSeed {
		if s.Row.ID == id && s.AccountID == accountID {
			m.AdvisorPersonasSeed[i].Row.Enabled = enabled
			return true, nil
		}
	}
	return false, nil
}

func (m *Memory) AdvisorPersonaDelete(_ context.Context, accountID, id string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, s := range m.AdvisorPersonasSeed {
		if s.Row.ID == id && s.AccountID == accountID {
			m.AdvisorPersonasSeed = append(m.AdvisorPersonasSeed[:i], m.AdvisorPersonasSeed[i+1:]...)
			return true, nil
		}
	}
	return false, nil
}

func (m *Memory) AdvisorPersonaLearning(_ context.Context, accountID, key string, adoptedCount, rejectedCount int, weight float64, notesJSON string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, s := range m.AdvisorPersonasSeed {
		if s.Row.Key == key && s.AccountID == accountID {
			m.AdvisorPersonasSeed[i].Row.AdoptedCount = adoptedCount
			m.AdvisorPersonasSeed[i].Row.RejectedCount = rejectedCount
			m.AdvisorPersonasSeed[i].Row.Weight = weight
			m.AdvisorPersonasSeed[i].Row.LearnedNotes = notesJSON
			return true, nil
		}
	}
	return false, nil
}

func (m *Memory) AdvisorLatestSession(_ context.Context, accountID string) (*AdvisorSessionRow, []AdvisorOpinionFull, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var latest *AdvisorSessionRow
	var ops []AdvisorOpinionFull
	for _, s := range m.AdvisorSessionsSeed {
		if s.AccountID != accountID {
			continue
		}
		if latest == nil || s.Session.CreatedAt.After(latest.CreatedAt) {
			cp := s.Session
			latest = &cp
			ops = s.Opinions
		}
	}
	if latest == nil {
		return nil, nil, nil
	}
	return latest, append([]AdvisorOpinionFull{}, ops...), nil
}

func (m *Memory) AdvisorSessionCreate(_ context.Context, accountID, trigger string, seed, draftRef *string, summary string, opinions []AdvisorOpinionFull) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	id := newCUIDish()
	sess := AdvisorSessionRow{ID: id, Trigger: trigger, TopicSeed: seed, DraftRef: draftRef, Status: "done", Summary: &summary, CreatedAt: time.Now()}
	ops := make([]AdvisorOpinionFull, 0, len(opinions))
	for _, o := range opinions {
		o.ID = newCUIDish()
		o.SessionID = id
		o.CreatedAt = time.Now()
		ops = append(ops, o)
	}
	m.AdvisorSessionsSeed = append(m.AdvisorSessionsSeed, struct {
		AccountID string
		Session   AdvisorSessionRow
		Opinions  []AdvisorOpinionFull
	}{accountID, sess, ops})
	return id, nil
}

func (m *Memory) AdvisorOpinionLookup(_ context.Context, accountID, opinionID string) (*AdvisorOpinionFull, *string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, s := range m.AdvisorSessionsSeed {
		if s.AccountID != accountID {
			continue
		}
		for _, o := range s.Opinions {
			if o.ID == opinionID {
				cp := o
				return &cp, s.Session.DraftRef, nil
			}
		}
	}
	return nil, nil, nil
}

func (m *Memory) AdvisorOpinionSetAdopted(_ context.Context, opinionID string, adopted bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for si, s := range m.AdvisorSessionsSeed {
		for oi, o := range s.Opinions {
			if o.ID == opinionID {
				m.AdvisorSessionsSeed[si].Opinions[oi].Adopted = &adopted
				return nil
			}
		}
	}
	return nil
}

func (m *Memory) AdvisorAdoptedForDraft(_ context.Context, accountID, draftID string, take int) ([]AdvisorOpinionFull, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []AdvisorOpinionFull{}
	for _, s := range m.AdvisorSessionsSeed {
		if s.AccountID != accountID || s.Session.DraftRef == nil || *s.Session.DraftRef != draftID {
			continue
		}
		for _, o := range s.Opinions {
			if o.Adopted != nil && *o.Adopted {
				out = append(out, o)
			}
		}
	}
	if len(out) > take {
		out = out[:take]
	}
	return out, nil
}

func (m *Memory) AdvisorHealthInputs(_ context.Context, accountID string) ([]AdvisorMetricRow, []AdvisorMetricRow, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, s := range m.AdvisorHealthSeed {
		if s.AccountID == accountID {
			return append([]AdvisorMetricRow{}, s.Posts...), append([]AdvisorMetricRow{}, s.Records...), nil
		}
	}
	return nil, nil, nil
}

func (m *Memory) AdvisorTriggerInputs(_ context.Context, accountID string) (int, int, int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if v, ok := m.AdvisorTriggerSeed[accountID]; ok {
		return v[0], v[1], v[2], nil
	}
	return 0, 0, 0, nil
}

func (m *Memory) AdvisorTopicUpsert(_ context.Context, accountID, opinionID, title, angle, rationale, scoresJSON string, totalScore int, mocked, degraded bool) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, t := range m.AdvisorTopicsSeed {
		if t.AccountID == accountID && t.OpinionID == opinionID {
			m.AdvisorTopicsSeed[i].State = "accepted"
			m.AdvisorTopicsSeed[i].RejectReason = nil
			return false, nil
		}
	}
	m.AdvisorTopicsSeed = append(m.AdvisorTopicsSeed, struct {
		AccountID, OpinionID, Title, Angle, Rationale, State string
		RejectReason                                         *string
		TotalScore                                           int
		Mocked                                               bool
		Scores                                               string
		Degraded                                             bool
	}{accountID, opinionID, title, angle, rationale, "accepted", nil, totalScore, mocked, scoresJSON, degraded})
	return true, nil
}

func (m *Memory) AdvisorTopicSetState(_ context.Context, accountID, opinionID, state string, rejectReason *string) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := 0
	for i, t := range m.AdvisorTopicsSeed {
		if t.AccountID == accountID && t.OpinionID == opinionID {
			m.AdvisorTopicsSeed[i].State = state
			m.AdvisorTopicsSeed[i].RejectReason = rejectReason
			n++
		}
	}
	return n, nil
}

// AdvisorRecentSession 一场历史会诊 + 已采纳建议原文（会诊连续性回顾块用，轮19-2）。
type AdvisorRecentSession struct {
	Session AdvisorSessionRow
	Adopted []string
}

func (p *Postgres) AdvisorRecentSessions(ctx context.Context, accountID string, take int) ([]AdvisorRecentSession, error) {
	rows, err := p.Pool.Query(ctx, `SELECT id,COALESCE(trigger,''),COALESCE(status,''),"topicSeed","draftRef",summary,"createdAt" FROM "AdvisorSession" WHERE "accountId"=$1 AND status='done' ORDER BY "createdAt" DESC LIMIT $2`, accountID, take)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AdvisorRecentSession
	for rows.Next() {
		var r AdvisorRecentSession
		if err := rows.Scan(&r.Session.ID, &r.Session.Trigger, &r.Session.Status, &r.Session.TopicSeed, &r.Session.DraftRef, &r.Session.Summary, &r.Session.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range out {
		orows, oerr := p.Pool.Query(ctx, `SELECT suggestion FROM "AdvisorOpinion" WHERE "sessionId"=$1 AND adopted=true ORDER BY "createdAt" ASC LIMIT 3`, out[i].Session.ID)
		if oerr != nil {
			continue
		}
		for orows.Next() {
			var sg string
			if err := orows.Scan(&sg); err == nil {
				out[i].Adopted = append(out[i].Adopted, sg)
			}
		}
		orows.Close()
	}
	return out, nil
}

func (m *Memory) AdvisorRecentSessions(_ context.Context, accountID string, take int) ([]AdvisorRecentSession, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var mine []struct {
		AccountID string
		Session   AdvisorSessionRow
		Opinions  []AdvisorOpinionFull
	}
	for _, s := range m.AdvisorSessionsSeed {
		if s.AccountID == accountID && s.Session.Status == "done" {
			mine = append(mine, s)
		}
	}
	sort.Slice(mine, func(i, j int) bool { return mine[i].Session.CreatedAt.After(mine[j].Session.CreatedAt) })
	out := []AdvisorRecentSession{}
	for _, s := range mine {
		if len(out) >= take {
			break
		}
		r := AdvisorRecentSession{Session: s.Session}
		for _, o := range s.Opinions {
			if o.Adopted != nil && *o.Adopted {
				r.Adopted = append(r.Adopted, o.Suggestion)
			}
			if len(r.Adopted) >= 3 {
				break
			}
		}
		out = append(out, r)
	}
	return out, nil
}
