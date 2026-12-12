package api

// 遗留 501 中纯逻辑可清项（本批清四项；其余保留闸门并注明依赖）：
//   - settings/account/deletion-preview：注销计划与 36 项清单（纯查库+纯判定）
//   - workflows/read-run：按工作区读一条 WorkflowRun（纯读）
//   - skills/capability/probe 的 model:route 子集：只选路不真调（channel:* 要真发消息，闸门内如实回）
//   - settings/bots/reveal：byok.manage 后解密回显本租户集成密钥（对位 actRevealBotSecrets）
// 保留闸门（外部依赖）：短信发码（request-bind-code）、账号注销执行（delete，级联+存根事务）、
// 真平台探测（keys test/check-all、bots diagnose/test/sync-chats、chatgpt 五路由、ilink）、
// automation run-now 与 skills 远程市场/蒸馏/配方执行、workflows start/health 导出（执行引擎/agentHealth 未迁）。

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"iyunci.cn/beacon/internal/account"
	"iyunci.cn/beacon/internal/httpx"
	"iyunci.cn/beacon/internal/store"
)

var beijingZone = time.FixedZone("CST", 8*3600)

// deletionPreview 对位 actDeletionPreview。
func (a *App) deletionPreview(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	ds, ok := a.Store.(store.DeletionStore)
	if !ok {
		notMigrated(w, "deletion store")
		return
	}
	data, err := ds.DeletionPlanData(r.Context(), s.TenantID, s.MemberID)
	if err != nil {
		httpx.JSON(w, 200, map[string]any{"ok": false, "error": "清单拉取失败，请重试"})
		return
	}
	plan := account.PlanDeletion(s.Role, account.PlanData{
		Plan: data.Plan, PlanExpiresAt: data.PlanExpiresAt, Others: data.Others, Counts: data.Counts,
	}, time.Now())
	var paidUntil any
	if plan.PaidUntil != nil {
		paidUntil = plan.PaidUntil.In(beijingZone).Format("2006-01-02")
	}
	var blocked any
	if plan.Blocked != "" {
		blocked = plan.Blocked
	}
	httpx.JSON(w, 200, map[string]any{
		"ok": true, "scope": plan.Scope, "inventory": plan.Inventory,
		"otherMembers": plan.OtherMembers, "blocked": blocked,
		"plan": plan.Plan, "paidUntil": paidUntil,
	})
}

// wfReadRun 对位 actReadWorkflowRun。
func (a *App) wfReadRun(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	var body struct {
		RunID string `json:"runId"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	rs, ok := a.Store.(store.WorkflowRunReadStore)
	if !ok {
		notMigrated(w, "workflow run store")
		return
	}
	run, _ := rs.WorkflowRunByID(r.Context(), s.WorkspaceID, body.RunID)
	if run == nil {
		httpx.JSON(w, 200, map[string]any{"ok": false, "error": "运行记录不存在"})
		return
	}
	logs := []any{}
	if strings.TrimSpace(run.Log) != "" {
		_ = json.Unmarshal([]byte(run.Log), &logs)
		if logs == nil {
			logs = []any{}
		}
	}
	out := map[string]any{
		"ok": true,
		"run": map[string]any{
			"runId": run.ID, "status": run.Status, "stepIndex": run.StepIndex, "logs": logs,
		},
	}
	if run.DraftID != nil {
		out["run"].(map[string]any)["draftId"] = *run.DraftID
	}
	if run.Error != nil {
		out["run"].(map[string]any)["error"] = *run.Error
	}
	httpx.JSON(w, 200, out)
}

// skillsCapabilityProbe 对位 actProbeCapability 的可迁子集。
func (a *App) skillsCapabilityProbe(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireAction(w, s, "content.view") {
		return
	}
	var body struct {
		ID string `json:"id"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	id := body.ID
	fail := func(msg string) { httpx.JSON(w, 200, map[string]any{"ok": false, "message": msg}) }
	if strings.HasPrefix(id, "channel:") {
		// 渠道探针 = 真发一条测试消息（主动发送未迁），如实回不可用，不假装发了。
		fail("渠道探测需要真发一条测试消息：需开启 bot 测试发送闸 BEACON_BOT_TEST_SEND=1 并用测试群（见 settings bots/test）")
		return
	}
	if id == "model:route" {
		// 只看能不能选到真实渠道，不真调（与 TS 同口径，不花钱）。
		if _, ready := a.llmGatewayFor(r.Context(), s); !ready {
			fail("选路落在 Mock：没有可用的真实渠道")
			return
		}
		httpx.JSON(w, 200, map[string]any{"ok": true, "message": "已有可用的真实渠道"})
		return
	}
	// 其余能力行依赖 capabilityRegistry（未迁），如实回。
	fail("这项能力的依赖注册表未迁，暂不能探测")
}

// botsReveal 对位 actRevealBotSecrets：byok.manage + 本工作区集成才回显。
func (a *App) botsReveal(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireAction(w, s, "byok.manage") {
		return
	}
	var body struct {
		ID string `json:"id"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	ss, ok := a.settingsStore(w)
	if !ok {
		return
	}
	rec, _ := ss.BotGet(r.Context(), s.WorkspaceID, body.ID)
	if rec == nil {
		httpx.JSON(w, 200, map[string]any{"ok": false, "error": "集成不存在"})
		return
	}
	sec := a.readBotSecretsMap(rec.SecretsEnc)
	get := func(k string) string {
		if v, ok := sec[k].(string); ok {
			return v
		}
		return ""
	}
	httpx.JSON(w, 200, map[string]any{"ok": true, "secrets": map[string]any{
		"signSecret": get("signSecret"), "appSecret": get("appSecret"),
		"verificationToken": get("verificationToken"), "encryptKey": get("encryptKey"),
	}})
}
