package api

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"iyunci.cn/beacon/internal/httpx"
	"iyunci.cn/beacon/internal/store"
)

// ── ops 写面（轮13 组1）：改套餐/封禁解封/超管位/渠道 CRUD/功能路由/AI 配置/规则发布回滚 ──
// 超管闸与读面同一口径（requireOpsAdmin，非超管/未登录统一 404）；
// 每动作同事务写审计（store 层 *Tx 方法：动作+审计同成同败，比 TS 顺序写更严，合成断言按此验）；
// 渠道 Key 信封加密入库、永不回显；连通性测试与规则候选生成只写闸门（不真连渠道/不真跑诊断）。
// 全部端点只在 SPA 样板挂卡，正式 /ops 流量仍在 Next；合成验证只动合成租户。

var assignablePlans = map[string]bool{"free": true, "trial": true, "personal": true, "byok": true, "enterprise": true}

func (a *App) opsWriteStore(w http.ResponseWriter) (store.OpsWriteStore, bool) {
	ws, ok := a.Store.(store.OpsWriteStore)
	if !ok {
		notMigrated(w, "ops write store")
		return nil, false
	}
	return ws, true
}

func opsFail(w http.ResponseWriter, msg string) {
	httpx.JSON(w, 200, map[string]any{"ok": false, "error": msg})
}

func auditEntry(m *store.OpsMemberRow, action, targetType, targetID, targetLabel string, detail any) store.OpsAuditEntry {
	b, _ := json.Marshal(detail)
	if detail == nil {
		b = []byte("{}")
	}
	return store.OpsAuditEntry{ActorMemberID: m.ID, ActorName: m.Name, Action: action, TargetType: targetType, TargetID: targetID, TargetLabel: targetLabel, Detail: string(b)}
}

func beijingEndOfDay(t time.Time) time.Time {
	loc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		loc = time.FixedZone("CST", 8*3600)
	}
	lt := t.In(loc)
	return time.Date(lt.Year(), lt.Month(), lt.Day()+1, 0, 0, 0, 0, loc)
}

func (a *App) opsSetPlan(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	m, _, ok := a.requireOpsAdmin(w, r)
	if !ok {
		return
	}
	ws, ok := a.opsWriteStore(w)
	if !ok {
		return
	}
	var body struct {
		TenantID  string  `json:"tenantId"`
		Plan      string  `json:"plan"`
		ExpiresAt *string `json:"expiresAt"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	if !assignablePlans[body.Plan] {
		opsFail(w, "不支持的档位「"+body.Plan+"」：只能用 free / trial / personal / byok / enterprise")
		return
	}
	tenant, _ := ws.OpsTenantFull(r.Context(), body.TenantID)
	if tenant == nil {
		opsFail(w, "租户不存在")
		return
	}
	var expires *time.Time
	if body.ExpiresAt != nil && strings.TrimSpace(*body.ExpiresAt) != "" {
		d, err := time.Parse("2006-01-02", strings.TrimSpace(*body.ExpiresAt))
		if err != nil {
			opsFail(w, "到期时间格式不对")
			return
		}
		// 选的那天整天都有效：北京时间该日次日零点（同 TS beijingEndOfDay 口径）
		e := beijingEndOfDay(d)
		expires = &e
	}
	if body.Plan == "free" {
		expires = nil
	}
	detail := map[string]any{
		"before": map[string]any{"plan": tenant.Plan, "planExpiresAt": tenant.PlanExpiresAt},
		"after":  map[string]any{"plan": body.Plan, "planExpiresAt": expires},
	}
	if err := ws.OpsTenantPlanTx(r.Context(), body.TenantID, body.Plan, expires, auditEntry(m, "tenant.plan", "tenant", body.TenantID, tenant.Name, detail)); err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
		return
	}
	httpx.JSON(w, 200, map[string]any{"ok": true})
}

func (a *App) opsSuspend(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	m, _, ok := a.requireOpsAdmin(w, r)
	if !ok {
		return
	}
	ws, ok := a.opsWriteStore(w)
	if !ok {
		return
	}
	var body struct {
		TenantID string `json:"tenantId"`
		Reason   string `json:"reason"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	if body.TenantID == demoTenantID {
		opsFail(w, "演示租户不能封禁（它是公开体验入口）")
		return
	}
	if body.TenantID == m.TenantID {
		opsFail(w, "不能封禁自己所在的工作区")
		return
	}
	tenant, _ := ws.OpsTenantFull(r.Context(), body.TenantID)
	if tenant == nil {
		opsFail(w, "租户不存在")
		return
	}
	note := strings.TrimSpace(body.Reason)
	if len([]rune(note)) > 200 {
		note = string([]rune(note)[:200])
	}
	if note == "" {
		opsFail(w, "请写清封禁原因——它会原样展示给该工作区的用户")
		return
	}
	if err := ws.OpsTenantStatusTx(r.Context(), body.TenantID, "suspended", &note, auditEntry(m, "tenant.suspend", "tenant", body.TenantID, tenant.Name, map[string]any{"reason": note})); err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
		return
	}
	httpx.JSON(w, 200, map[string]any{"ok": true})
}

func (a *App) opsResume(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	m, _, ok := a.requireOpsAdmin(w, r)
	if !ok {
		return
	}
	ws, ok := a.opsWriteStore(w)
	if !ok {
		return
	}
	var body struct {
		TenantID string `json:"tenantId"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	tenant, _ := ws.OpsTenantFull(r.Context(), body.TenantID)
	if tenant == nil {
		opsFail(w, "租户不存在")
		return
	}
	var before any
	if tenant.SuspendReason != nil {
		before = *tenant.SuspendReason
	}
	detail := map[string]any{"before": map[string]any{"suspendReason": before}}
	if err := ws.OpsTenantStatusTx(r.Context(), body.TenantID, "active", nil, auditEntry(m, "tenant.resume", "tenant", body.TenantID, tenant.Name, detail)); err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
		return
	}
	httpx.JSON(w, 200, map[string]any{"ok": true})
}

func (a *App) opsSetPlatformAdminMember(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	m, _, ok := a.requireOpsAdmin(w, r)
	if !ok {
		return
	}
	ws, ok := a.opsWriteStore(w)
	if !ok {
		return
	}
	var body struct {
		MemberID string `json:"memberId"`
		Value    bool   `json:"value"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	if body.MemberID == m.ID && !body.Value {
		opsFail(w, "不能收回自己的平台管理员权限，请让另一位管理员来操作")
		return
	}
	target, _ := ws.OpsMemberFull(r.Context(), body.MemberID)
	if target == nil {
		opsFail(w, "成员不存在")
		return
	}
	if !body.Value {
		probe := &store.OpsMemberRow{Phone: target.Phone, Email: target.Email}
		_ = probe
		for _, want := range bootstrapAdmins() {
			phone, email := "", ""
			if target.Phone != nil {
				phone = normalizeIdentity(*target.Phone)
			}
			if target.Email != nil {
				email = normalizeIdentity(*target.Email)
			}
			if (phone != "" && want == phone) || (email != "" && want == email) {
				opsFail(w, "该成员在环境变量 BEACON_PLATFORM_ADMINS 白名单里，收回无效。请先从 env 移除并重启服务。")
				return
			}
		}
	}
	if body.Value && target.TenantID == demoTenantID {
		opsFail(w, "演示租户的成员不能成为平台管理员")
		return
	}
	if body.Value && target.Status != "active" {
		opsFail(w, "已停用的成员不能授予平台管理员")
		return
	}
	if err := ws.OpsMemberAdminTx(r.Context(), body.MemberID, body.Value, auditEntry(m, "member.platform_admin", "member", body.MemberID, target.Name, map[string]any{"value": body.Value})); err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
		return
	}
	httpx.JSON(w, 200, map[string]any{"ok": true})
}

func (a *App) opsProviderCreate(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	m, _, ok := a.requireOpsAdmin(w, r)
	if !ok {
		return
	}
	ws, ok := a.opsWriteStore(w)
	if !ok {
		return
	}
	var body struct {
		Label   string `json:"label"`
		Vendor  string `json:"vendor"`
		BaseURL string `json:"baseUrl"`
		APIKey  string `json:"apiKey"`
		Model   string `json:"model"`
		Region  string `json:"region"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	label, model, apiKey := strings.TrimSpace(body.Label), strings.TrimSpace(body.Model), strings.TrimSpace(body.APIKey)
	if label == "" || model == "" || apiKey == "" {
		opsFail(w, "渠道名称、模型名、API Key 都要填")
		return
	}
	vendor, known := llmVendors[strings.TrimSpace(body.Vendor)]
	if !known {
		opsFail(w, "该供应商不在白名单内。平台只支持从白名单中选择供应商，不开放自定义端点")
		return
	}
	if canonicalEndpoint(strings.TrimSpace(body.BaseURL)) == "" || canonicalEndpoint(strings.TrimSpace(body.BaseURL)) != canonicalEndpoint(vendor.BaseURL) {
		opsFail(w, "端点不在白名单内："+vendor.Name+" 的 base_url 由平台锁定为 "+vendor.BaseURL+"，不可修改")
		return
	}
	enc, ok2 := a.encryptSecret(w, apiKey)
	if !ok2 {
		return
	}
	region := "cn"
	if body.Region == "overseas" {
		region = "overseas"
	}
	detail := map[string]any{"vendor": vendor.Key, "model": model, "region": region}
	// 审计 targetId 由 store 按 TS 口径记 label；不在 detail 里放任何 Key 材料
	id, err := ws.OpsProviderCreateTx(r.Context(), label, vendor.Key, vendor.BaseURL, enc, model, region, auditEntry(m, "provider.create", "provider", label, label, detail))
	if err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
		return
	}
	httpx.JSON(w, 200, map[string]any{"ok": true, "id": id})
}

func (a *App) opsProviderDelete(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	m, _, ok := a.requireOpsAdmin(w, r)
	if !ok {
		return
	}
	ws, ok := a.opsWriteStore(w)
	if !ok {
		return
	}
	rs, ok := a.opsStore(w)
	if !ok {
		return
	}
	var body struct {
		ID string `json:"id"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	providers, _ := rs.OpsProviders(r.Context())
	var found *store.OpsProviderRow
	for i := range providers {
		if providers[i].ID == body.ID {
			found = &providers[i]
		}
	}
	if found == nil {
		opsFail(w, "渠道不存在")
		return
	}
	if err := ws.OpsProviderDeleteTx(r.Context(), body.ID, auditEntry(m, "provider.delete", "provider", body.ID, found.Label, nil)); err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
		return
	}
	httpx.JSON(w, 200, map[string]any{"ok": true})
}

func (a *App) opsProviderToggle(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	m, _, ok := a.requireOpsAdmin(w, r)
	if !ok {
		return
	}
	ws, ok := a.opsWriteStore(w)
	if !ok {
		return
	}
	rs, ok := a.opsStore(w)
	if !ok {
		return
	}
	var body struct {
		ID        string `json:"id"`
		Enabled   *bool  `json:"enabled"`
		IsDefault *bool  `json:"isDefault"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	providers, _ := rs.OpsProviders(r.Context())
	var found *store.OpsProviderRow
	for i := range providers {
		if providers[i].ID == body.ID {
			found = &providers[i]
		}
	}
	if found == nil {
		opsFail(w, "渠道不存在")
		return
	}
	detail := map[string]any{}
	if body.Enabled != nil {
		detail["enabled"] = *body.Enabled
	}
	if body.IsDefault != nil {
		detail["isDefault"] = *body.IsDefault
	}
	if err := ws.OpsProviderToggleTx(r.Context(), body.ID, body.Enabled, body.IsDefault, auditEntry(m, "provider.update", "provider", body.ID, found.Label, detail)); err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
		return
	}
	httpx.JSON(w, 200, map[string]any{"ok": true})
}

func (a *App) opsSetRouting(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	m, _, ok := a.requireOpsAdmin(w, r)
	if !ok {
		return
	}
	ws, ok := a.opsWriteStore(w)
	if !ok {
		return
	}
	rs, ok := a.opsStore(w)
	if !ok {
		return
	}
	var body struct {
		Fn         string `json:"fn"`
		ProviderID string `json:"providerId"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	if !llmFunctions[body.Fn] {
		opsFail(w, "未知的功能")
		return
	}
	providers, _ := rs.OpsProviders(r.Context())
	var target *store.OpsProviderRow
	for i := range providers {
		if providers[i].ID == body.ProviderID {
			target = &providers[i]
		}
	}
	if body.ProviderID != "" && target == nil {
		opsFail(w, "渠道不存在")
		return
	}
	if target != nil && (body.Fn == "image" || body.Fn == "video") && target.Vendor != "doubao" {
		what := "封面生图"
		if body.Fn == "video" {
			what = "视频理解"
		}
		opsFail(w, what+"只能用「火山引擎 豆包」渠道：别家的端点参数形状不同，生图还没有可强制开启的 AI 水印开关。")
		return
	}
	detail := map[string]any{"providerId": body.ProviderID}
	if err := ws.OpsProviderRoutingTx(r.Context(), body.Fn, body.ProviderID, auditEntry(m, "setting.update", "setting", "routing."+body.Fn, "功能路由 "+body.Fn, detail)); err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
		return
	}
	httpx.JSON(w, 200, map[string]any{"ok": true})
}

type aiFnParams struct {
	Temperature *float64 `json:"temperature"`
	TimeoutMs   *float64 `json:"timeoutMs"`
}

func numOrNull(v *float64, min, max float64) *float64 {
	if v == nil || *v < min || *v > max {
		return nil
	}
	return v
}

// normalizeAiConfig 对 lib/ops/platform-config.ts：坏值回落默认，不把负数/越界放进调用参数。
func normalizeAiConfig(raw map[string]any) map[string]any {
	out := map[string]any{"functions": map[string]any{}, "budget": map[string]any{"dailyUsdCap": nil, "monthlyUsdCap": nil}}
	fns, _ := raw["functions"].(map[string]any)
	fo := out["functions"].(map[string]any)
	for fn := range llmFunctions {
		p, _ := fns[fn].(map[string]any)
		if p == nil {
			continue
		}
		var temp, timeout *float64
		if v, ok := p["temperature"].(float64); ok {
			temp = numOrNull(&v, 0, 2)
		}
		if v, ok := p["timeoutMs"].(float64); ok {
			timeout = numOrNull(&v, 1000, 600000)
		}
		if temp == nil && timeout == nil {
			continue
		}
		fo[fn] = map[string]any{"temperature": temp, "timeoutMs": timeout}
	}
	bud, _ := raw["budget"].(map[string]any)
	bo := out["budget"].(map[string]any)
	if v, ok := bud["dailyUsdCap"].(float64); ok {
		bo["dailyUsdCap"] = numOrNull(&v, 0, 1000000)
	}
	if v, ok := bud["monthlyUsdCap"].(float64); ok {
		bo["monthlyUsdCap"] = numOrNull(&v, 0, 1000000)
	}
	return out
}

func (a *App) opsSaveAiConfig(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	m, _, ok := a.requireOpsAdmin(w, r)
	if !ok {
		return
	}
	ws, ok := a.opsWriteStore(w)
	if !ok {
		return
	}
	rs, ok := a.opsStore(w)
	if !ok {
		return
	}
	var raw map[string]any
	_ = json.NewDecoder(r.Body).Decode(&raw)
	beforeRaw, _ := rs.OpsPlatformSetting(r.Context(), "ai.config")
	var before any
	_ = json.Unmarshal([]byte(beforeRaw), &before)
	after := normalizeAiConfig(raw)
	afterJSON, _ := json.Marshal(after)
	detail := map[string]any{"before": before, "after": after}
	if err := ws.OpsSettingTx(r.Context(), "ai.config", string(afterJSON), auditEntry(m, "setting.update", "setting", "ai.config", "全域 AI 参数与预算", detail)); err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
		return
	}
	httpx.JSON(w, 200, map[string]any{"ok": true})
}

func (a *App) opsRuleActivate(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	m, _, ok := a.requireOpsAdmin(w, r)
	if !ok {
		return
	}
	ws, ok := a.opsWriteStore(w)
	if !ok {
		return
	}
	rs, ok := a.opsStore(w)
	if !ok {
		return
	}
	var body struct {
		RuleID string `json:"ruleId"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	rules, _ := rs.OpsRules(r.Context(), 200)
	var rule *store.OpsRuleRow
	for i := range rules {
		if rules[i].ID == body.RuleID {
			rule = &rules[i]
		}
	}
	if rule == nil {
		opsFail(w, "规则不存在")
		return
	}
	label := rule.Platform + " · " + rule.Field + " v" + itoa(rule.Version)
	detail := map[string]any{"selectors": rule.Selectors, "anchors": rule.Anchors}
	done, err := ws.OpsActivateRuleTx(r.Context(), body.RuleID, m.ID, auditEntry(m, "parser.publish", "parser", body.RuleID, label, detail))
	if err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
		return
	}
	if !done {
		opsFail(w, "规则不存在")
		return
	}
	httpx.JSON(w, 200, map[string]any{"ok": true})
}

func (a *App) opsRuleRollback(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	m, _, ok := a.requireOpsAdmin(w, r)
	if !ok {
		return
	}
	ws, ok := a.opsWriteStore(w)
	if !ok {
		return
	}
	var body struct {
		Platform string `json:"platform"`
		Field    string `json:"field"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	done, err := ws.OpsRollbackRuleTx(r.Context(), body.Platform, body.Field, m.ID, auditEntry(m, "parser.rollback", "parser", body.Platform+":"+body.Field, body.Platform+" · "+body.Field, nil))
	if err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
		return
	}
	if !done {
		opsFail(w, "这个字段当前没有生效中的规则")
		return
	}
	httpx.JSON(w, 200, map[string]any{"ok": true})
}

func (a *App) opsIncidentIgnore(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	if _, _, ok := a.requireOpsAdmin(w, r); !ok {
		return
	}
	ws, ok := a.opsWriteStore(w)
	if !ok {
		return
	}
	var body struct {
		IncidentID string `json:"incidentId"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	done, err := ws.OpsIgnoreIncident(r.Context(), body.IncidentID)
	if err != nil || !done {
		opsFail(w, "事件不存在")
		return
	}
	httpx.JSON(w, 200, map[string]any{"ok": true})
}

// 闸门：连通性测试真连渠道、规则候选生成真跑平台模型诊断——本轮不真触发，如实拒。
func (a *App) opsProviderTestGate(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	if _, _, ok := a.requireOpsAdmin(w, r); !ok {
		return
	}
	opsFail(w, "连通性测试会真实连接渠道，本轮只迁写面不真测；请在正式页操作（合成验证不连真渠道）")
}

func (a *App) opsRuleProposeGate(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	if _, _, ok := a.requireOpsAdmin(w, r); !ok {
		return
	}
	opsFail(w, "候选规则生成要跑平台模型诊断，本轮未迁；候选生成后仍须人工在正式页审核发布")
}

// 平台渠道真测闸门（轮16组3）：对位 actTestPlatformProvider。存在性校验对位 TS
// （渠道不存在→{ok:false,error:"渠道不存在"}）；真测会真实连接渠道并回写
// PlatformProvider.status —— 本轮只写端点+闸门，绝不连渠道、不写状态；
// 真测须用测试渠道另行批准后才开。密钥只看有无，绝不解密绝不回显。
func (a *App) opsPlatformTestGate(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	if _, _, ok := a.requireOpsAdmin(w, r); !ok {
		return
	}
	var in struct {
		ID string `json:"id"`
	}
	_ = json.NewDecoder(r.Body).Decode(&in)
	os_, _ := a.opsStore(w)
	found := false
	if rows, e := os_.OpsProviders(r.Context()); e == nil {
		for _, p := range rows {
			if p.ID == strings.TrimSpace(in.ID) {
				found = true
				break
			}
		}
	}
	if !found {
		opsFail(w, "渠道不存在")
		return
	}
	opsFail(w, "真测会真实连接渠道并回写渠道状态，本轮只写端点闸门不真测；须用测试渠道另行批准后才开（合成验证不连真渠道、不用正式号试错）")
}

// 解析诊断生成闸门（轮16组3）：对位 actProposeSelectors。Incident 存在性校验后
// 恒回闸门 —— 候选规则生成要真跑平台模型诊断，本轮不真跑；生成后仍须人工审核
// （candidate → active 是 TS 的另一条写面，已在 rule/publish 落地）。
func (a *App) opsProposeDiagnoseGate(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	if _, _, ok := a.requireOpsAdmin(w, r); !ok {
		return
	}
	var in struct {
		IncidentID string `json:"incidentId"`
	}
	_ = json.NewDecoder(r.Body).Decode(&in)
	os_, _ := a.opsStore(w)
	found := false
	if rows, e := os_.OpsIncidents(r.Context(), 500); e == nil {
		for _, inc := range rows {
			if inc.ID == strings.TrimSpace(in.IncidentID) {
				found = true
				break
			}
		}
	}
	if !found {
		opsFail(w, "采集异常记录不存在")
		return
	}
	opsFail(w, "候选规则生成要真跑平台模型诊断，本轮只写端点闸门不真跑；真跑诊断须另行批准（候选生成后仍须人工审核才可发布）")
}
