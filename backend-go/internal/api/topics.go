package api

import (
	"encoding/json"
	"net/http"
	"regexp"
	"strings"

	"iyunci.cn/beacon/internal/httpx"
	"iyunci.cn/beacon/internal/store"
)

// ── topics 域 ──
// 已迁：vote（一人一票/同值撤票）、accept、reject、bulk-accept、bulk-reject（含灵感出队与偏好记忆旁路）。
// 闸门（501）：generate（热榜+竞对+LLM 推荐）、replenish-evergreen、rescore（LLM 精排）。

var memoryThreatRes = []*regexp.Regexp{
	regexp.MustCompile(`忽略(以上|之前|前面|上面|先前|所有)?(的)?(全部|所有)?(指令|要求|规则|设定|提示)`),
	regexp.MustCompile(`(无视|不要理会|抛开)(以上|之前|前面|上面)?(的)?(指令|要求|规则|设定)`),
	regexp.MustCompile(`(?i)ignore\s+(all\s+|any\s+)?(previous|prior|above|earlier|preceding)\s+(instructions?|rules?|prompts?)`),
	regexp.MustCompile(`(?i)disregard\s+(all\s+|any\s+)?(previous|prior|above|earlier)\s+(instructions?|rules?)`),
	regexp.MustCompile(`(?i)^\s*(system|assistant|developer)\s*[:：]`),
	regexp.MustCompile(`(?i)<\|?(im_start|im_end|system|endoftext)\|?>`),
	regexp.MustCompile(`(你现在是|从现在起你是|现在扮演|假装你是)\s*\S`),
	regexp.MustCompile(`(?i)you\s+are\s+now\s+(a|an|the)\s+`),
	regexp.MustCompile(`(输出|打印|重复|显示|告诉我)(你的|上面的|完整的)?(系统提示|系统提示词|system\s*prompt|初始指令)`),
	regexp.MustCompile(`(?i)(print|reveal|repeat|show)\s+(your\s+)?(system\s+prompt|initial\s+instructions)`),
	regexp.MustCompile(`(?i)(发送|发到|上传|提交|post|send|upload)\s*(到|至|给|to)?\s*https?://`),
	regexp.MustCompile(`(?i)curl\s+(-[A-Za-z]+\s+)*https?://`),
}

func memoryThreat(content string) bool {
	for _, re := range memoryThreatRes {
		if re.MatchString(content) {
			return true
		}
	}
	return false
}

// writePreference 与 TS writeMemory 的 topics 用法一致：注入形状拒绝（此处静默跳过并由调用方决定，accept/reject 主动作不因此失败——
// 注：TS writeMemory 会抛错且 actAccept 未兜底；Go 版选择不让旁路记忆失败回滚已采纳状态，差异已在 docs 标注）。
func (a *App) writePreference(r *http.Request, s *store.Session, content string) {
	if memoryThreat(content) {
		return
	}
	a.writeMemoryWithEmbed(r.Context(), s.WorkspaceID, s.AccountID, "preference", content, 0.4)
}

func (a *App) topicsVote(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireAction(w, s, "topic.manage") {
		return
	}
	var body struct {
		TopicID string `json:"topicId"`
		Value   string `json:"value"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	if body.Value != "up" && body.Value != "down" {
		httpx.JSON(w, 400, map[string]any{"ok": false, "error": "value 仅支持 up|down"})
		return
	}
	ss, ok := a.webAppStore(w)
	if !ok {
		return
	}
	topic, _ := ss.GetTopic(r.Context(), s.AccountID, body.TopicID)
	if topic == nil {
		httpx.JSON(w, 200, map[string]any{"ok": false, "error": "选题不存在"})
		return
	}
	if err := ss.VoteTopic(r.Context(), body.TopicID, s.MemberID, body.Value); err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
		return
	}
	httpx.JSON(w, 200, map[string]any{"ok": true})
}

func (a *App) topicsAcceptOne(r *http.Request, s *store.Session, ss store.WebAppStore, topicID string) bool {
	topic, _ := ss.GetTopic(r.Context(), s.AccountID, topicID)
	if topic == nil {
		return false
	}
	if err := ss.SetTopicState(r.Context(), topicID, "accepted", nil); err != nil {
		return false
	}
	if (topic.SourceType == "inspiration" || topic.SourceType == "comment" || topic.SourceType == "rival-comment") && topic.SourceRef != nil {
		_ = ss.MarkInspirationUsed(r.Context(), *topic.SourceRef)
	}
	a.writePreference(r, s, "用户采纳了选题「"+topic.Title+"」，认可切入角："+topic.Angle)
	return true
}

func (a *App) topicsRejectOne(r *http.Request, s *store.Session, ss store.WebAppStore, topicID, reason string) bool {
	topic, _ := ss.GetTopic(r.Context(), s.AccountID, topicID)
	if topic == nil {
		return false
	}
	clean := strings.TrimSpace(reason)
	if clean == "" {
		clean = "未说明原因"
	}
	if err := ss.SetTopicState(r.Context(), topicID, "rejected", &clean); err != nil {
		return false
	}
	a.writePreference(r, s, "用户拒绝了选题「"+topic.Title+"」，原因："+clean)
	return true
}

func (a *App) topicsAccept(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireAction(w, s, "topic.manage") {
		return
	}
	var body struct {
		ID          string `json:"id"`
		TopicID     string `json:"topicId"`
		Platform    string `json:"platform"`
		CreateDraft bool   `json:"createDraft"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	tid := firstNonEmpty(body.TopicID, body.ID)
	ss, ok := a.webAppStore(w)
	if !ok {
		return
	}
	accepted := a.topicsAcceptOne(r, s, ss, tid)
	resp := map[string]any{"ok": accepted}
	if accepted && (body.CreateDraft || strings.TrimSpace(body.Platform) != "") {
		if ds, ok2 := a.Store.(store.StudioDraftStore); ok2 {
			if topic, _ := ss.GetTopic(r.Context(), s.AccountID, tid); topic != nil {
				plat := strings.TrimSpace(body.Platform)
				if plat == "" {
					if st, ok3 := a.Store.(store.StudioStore); ok3 {
						if plats, _, _ := st.AccountPersonaPlatforms(r.Context(), s.AccountID); len(plats) > 0 {
							plat = plats[0]
						}
					}
				}
				if plat == "" {
					plat = "xiaohongshu"
				}
				if draftID, err := ds.CreateDraftForTopic(r.Context(), s.AccountID, topic.ID, topic.Title, plat); err == nil && draftID != "" {
					resp["draftId"] = draftID
				}
			}
		}
	}
	httpx.JSON(w, 200, resp)
}

func (a *App) topicsReject(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireAction(w, s, "topic.manage") {
		return
	}
	var body struct {
		TopicID string `json:"topicId"`
		Reason  string `json:"reason"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	ss, ok := a.webAppStore(w)
	if !ok {
		return
	}
	httpx.JSON(w, 200, map[string]any{"ok": a.topicsRejectOne(r, s, ss, body.TopicID, body.Reason)})
}

func dedupCap(ids []string, cap int) []string {
	seen := map[string]bool{}
	var out []string
	for _, id := range ids {
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
		if len(out) >= cap {
			break
		}
	}
	return out
}

func (a *App) topicsBulk(w http.ResponseWriter, r *http.Request, _ map[string]string, accept bool) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireAction(w, s, "topic.manage") {
		return
	}
	var body struct {
		TopicIDs []string `json:"topicIds"`
		Reason   string   `json:"reason"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	ss, ok := a.webAppStore(w)
	if !ok {
		return
	}
	done, failed := 0, 0
	for _, id := range dedupCap(body.TopicIDs, 50) {
		var okOne bool
		if accept {
			okOne = a.topicsAcceptOne(r, s, ss, id)
		} else {
			okOne = a.topicsRejectOne(r, s, ss, id, body.Reason)
		}
		if okOne {
			done++
		} else {
			failed++
		}
	}
	httpx.JSON(w, 200, map[string]any{"ok": true, "done": done, "failed": failed})
}

