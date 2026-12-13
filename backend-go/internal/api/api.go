package api

import (
	"encoding/json"
	"iyunci.cn/beacon/internal/auth"
	"iyunci.cn/beacon/internal/config"
	"iyunci.cn/beacon/internal/httpx"
	"iyunci.cn/beacon/internal/platform"
	"iyunci.cn/beacon/internal/store"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type App struct {
	Cfg      config.Config
	Store    store.Store
	Auth     auth.Service
	Log      *slog.Logger
	Platform *platform.Client
}

func New(cfg config.Config, st store.Store, log *slog.Logger) *App {
	return &App{
		Cfg:      cfg,
		Store:    st,
		Auth:     auth.Service{Store: st},
		Log:      log,
		Platform: platform.New(platform.LoadConfigFromEnv(), nil),
	}
}

func (a *App) Router() *httpx.Router {
	r := httpx.NewRouter()
	r.Use(httpx.RequestID)
	if a.Log != nil {
		r.Use(httpx.Recover(a.Log))
		r.Use(httpx.AccessLog(a.Log))
	}
	// 健康（现有路径 /api/health，同时给 /healthz 别名供探针）
	r.Add("GET", "/api/health", a.health)
	// 云磁统一平台接入（账号中心、Webhook 事件）
	r.Add("POST", "/api/app/platform-events", a.platformEvents)
	r.Add("GET", "/api/app/auth/platform-login", a.platformLoginRedirect)
	r.Add("POST", "/api/app/auth/platform-send-code", a.platformSendCode)
	r.Add("POST", "/api/app/auth/platform-verify-code", a.platformVerifyCode)
	r.Add("POST", "/api/app/auth/platform-token", a.platformTokenExchange)
	r.Add("GET", "/auth/callback", a.platformOAuthCallback)
	r.Add("GET", "/v1/oauth/wechat/callback", a.platformWechatCallbackBridge)
	r.Add("GET", "/api/app/notifications", a.notificationsList)
	r.Add("GET", "/api/auth/oa/magic", a.oaMagic)
	r.Add("GET", "/api/auth/local/magic", a.localMagic)
	r.Add("GET", "/api/auth/oa/feishu/redirect", a.feishuRedirect)
	r.Add("GET", "/api/auth/oa/feishu/callback", a.feishuCallback)
	r.Add("GET", "/api/auth/wechat/redirect", a.wechatRedirect)
	r.Add("GET", "/api/auth/wechat/callback", a.wechatCallback)
	r.Add("GET", "/api/auth/weibo/redirect", a.weiboRedirect)
	r.Add("GET", "/api/auth/weibo/callback", a.weiboCallback)
	r.Add("POST", "/api/app/notifications/read", a.notificationsRead)
	r.Add("GET", "/api/app/notifications/channels", a.notificationsChannels)
	// settings/api-token 域
	r.Add("GET", "/api/app/settings/api-tokens", a.apiTokensList)
	r.Add("POST", "/api/app/settings/api-tokens", a.apiTokensIssue)
	r.Add("POST", "/api/app/settings/api-tokens/revoke", a.apiTokensRevoke)
	// members 域
	r.Add("GET", "/api/app/members", a.membersList)
	r.Add("POST", "/api/app/members/invites", a.membersCreateInvite)
	r.Add("POST", "/api/app/members/invites/revoke", a.membersRevokeInvite)
	r.Add("POST", "/api/app/members/role", a.membersChangeRole)
	r.Add("POST", "/api/app/members/status", a.membersSetStatus)
	r.Add("POST", "/api/app/members/remove", a.membersRemove)
	r.Add("POST", "/api/app/members/login-link", a.membersLoginLink)
	// 网页 extension 域 + desktop 闸门
	r.Add("POST", "/api/app/extension/tools/toggle", a.extToggleTool)
	r.Add("POST", "/api/app/extension/tasks/cancel", a.extCancelTask)
	r.Add("POST", "/api/app/extension/browser-read", a.extSetBrowserRead)
	r.Add("POST", "/api/app/desktop/check-update", a.desktopCheckUpdate)
	r.Add("POST", "/api/app/desktop/start-update", a.desktopStartUpdate)
	// topics 域
	r.Add("GET", "/api/app/topics", a.topicsListFull)
	r.Add("GET", "/api/app/advisor/panel", a.advisorPanel)
	r.Add("POST", "/api/app/advisor/convene", a.advisorConvene)
	r.Add("POST", "/api/app/advisor/convene-draft", a.advisorConveneDraft)
	r.Add("POST", "/api/app/advisor/verdict", a.advisorVerdict)
	r.Add("POST", "/api/app/advisor/revise", a.advisorRevise)
	r.Add("POST", "/api/app/advisor/persona/upsert", a.advisorPersonaUpsert)
	r.Add("POST", "/api/app/advisor/persona/toggle", a.advisorPersonaToggle)
	r.Add("POST", "/api/app/advisor/persona/delete", a.advisorPersonaDelete)
	// topics 冷启动来源解锁卡：与向导 readiness 同一 loadReadiness 口径（轮11已迁 computeReadiness）
	r.Add("GET", "/api/app/topics/readiness", a.onboardingReadiness)
	r.Add("GET", "/api/app/topics/battle-cards", a.topicsBattleCards)
	r.Add("POST", "/api/app/hotlists/analyze", a.hotlistsAnalyze)
	r.Add("POST", "/api/app/hotlists/adopt", a.hotlistsAdopt)
	r.Add("POST", "/api/app/hotlists/ingest", a.hotlistsIngest)
	r.Add("POST", "/api/app/topics/vote", a.topicsVote)
	r.Add("POST", "/api/app/topics/accept", a.topicsAccept)
	r.Add("POST", "/api/app/topics/reject", a.topicsReject)
	r.Add("POST", "/api/app/topics/bulk-accept", func(w http.ResponseWriter, r *http.Request, p map[string]string) { a.topicsBulk(w, r, p, true) })
	r.Add("POST", "/api/app/topics/bulk-reject", func(w http.ResponseWriter, r *http.Request, p map[string]string) { a.topicsBulk(w, r, p, false) })
	r.Add("POST", "/api/app/topics/generate", func(w http.ResponseWriter, r *http.Request, p map[string]string) { a.topicsLLM(w, r, "generate") })
	r.Add("POST", "/api/app/topics/replenish", func(w http.ResponseWriter, r *http.Request, p map[string]string) { a.topicsLLM(w, r, "replenish") })
	r.Add("POST", "/api/app/topics/rescore", a.topicsRescore)
	// data 域
	r.Add("GET", "/api/app/data/overview", a.dataOverview)
	r.Add("GET", "/api/app/data/timing", a.dataTiming)
	r.Add("GET", "/api/app/data/health", a.dataHealth)
	r.Add("GET", "/api/app/data/growth", a.dataGrowth)
	r.Add("GET", "/api/app/data/same-age", a.dataSameAge)
	r.Add("GET", "/api/app/data/readers", a.dataReaders)
	r.Add("GET", "/api/app/data/decision", a.dataDecision)
	r.Add("GET", "/api/app/data/guardrails", a.dataGuardrails)
	r.Add("GET", "/api/app/data/audience", a.dataAudience)
	r.Add("POST", "/api/app/data/backfill", a.dataBackfill)
	r.Add("POST", "/api/app/data/update-metrics", a.dataUpdateMetrics)
	r.Add("POST", "/api/app/data/attach-url", a.dataAttachURL)
	r.Add("POST", "/api/app/data/import", a.dataImport)
	r.Add("POST", "/api/app/data/export", a.dataExport)
	r.Add("POST", "/api/app/data/generate-review", a.dataReview)
	// settings 其余子域
	r.Add("POST", "/api/app/settings/automation/set", a.settingsAutomationSet)
	r.Add("POST", "/api/app/settings/automation/run-now", a.automationRunNow)
	r.Add("POST", "/api/app/settings/password/set", a.settingsSetPassword)
	r.Add("POST", "/api/app/settings/keys/providers/add", a.keysAddProvider)
	r.Add("POST", "/api/app/settings/keys/providers/delete", a.keysDeleteProvider)
	r.Add("POST", "/api/app/settings/keys/providers/set-default", a.keysSetDefault)
	r.Add("POST", "/api/app/settings/keys/providers/set-routing", a.keysSetRouting)
	r.Add("POST", "/api/app/settings/keys/providers/test", a.settingsProviderTest)
	r.Add("POST", "/api/app/settings/keys/publish-credential/save", a.keysSavePublishCred)
	r.Add("POST", "/api/app/settings/keys/publish-credential/delete", a.keysDeletePublishCred)
	r.Add("POST", "/api/app/settings/keys/publish-credential/test", a.keysTestPublishCred)
	r.Add("POST", "/api/app/settings/keys/check-all", a.settingsCheckAll)
	r.Add("POST", "/api/app/settings/ingest/issue", a.keysIssueIngest)
	r.Add("POST", "/api/app/settings/ingest/revoke", a.keysRevokeIngest)
	r.Add("POST", "/api/app/settings/ingest/revoke-legacy", a.keysRevokeLegacyIngest)
	r.Add("POST", "/api/app/settings/ingest/disable", a.keysDisableIngest)
	r.Add("POST", "/api/app/settings/bots/save", a.settingsBotSave)
	r.Add("POST", "/api/app/settings/bots/toggle", a.settingsBotToggle)
	r.Add("POST", "/api/app/settings/bots/delete", a.settingsBotDelete)
	r.Add("POST", "/api/app/settings/bots/set-agent", a.settingsBotSetAgent)
	r.Add("POST", "/api/app/settings/bots/reveal", a.botsReveal)
	r.Add("POST", "/api/app/settings/bots/diagnose", a.botsDiagnose)
	r.Add("POST", "/api/app/settings/bots/test", a.botsTest)
	r.Add("POST", "/api/app/settings/bots/sync-chats", a.botsSyncChats)
	r.Add("POST", "/api/app/settings/bots/ilink/qr", a.ilinkQR)
	r.Add("POST", "/api/app/settings/bots/ilink/status", a.ilinkStatus)
	r.Add("POST", "/api/app/settings/chatgpt/start-login", a.chatgptStartLogin)
	r.Add("POST", "/api/app/settings/chatgpt/poll-login", a.chatgptPollLogin)
	r.Add("POST", "/api/app/settings/chatgpt/import-cli", a.chatgptImportCLI)
	r.Add("POST", "/api/app/settings/chatgpt/set-model", a.chatgptSetModel)
	r.Add("POST", "/api/app/settings/chatgpt/disconnect", a.chatgptDisconnect)
	r.Add("POST", "/api/app/settings/shell/save", a.settingsShellSave)
	r.Add("POST", "/api/app/settings/shell/detect-cdp", a.settingsDetectCdp)
	r.Add("POST", "/api/app/settings/shell/toggle-browser", a.settingsToggleBrowser)
	r.Add("POST", "/api/app/settings/account/bind-phone", a.accountBindPhone)
	r.Add("POST", "/api/app/settings/account/request-bind-code", a.requestBindCode)
	r.Add("POST", "/api/app/settings/account/unbind-phone", func(w http.ResponseWriter, r *http.Request, p map[string]string) { a.accountUnbind(w, r, p, false) })
	r.Add("POST", "/api/app/settings/account/unbind-wechat", func(w http.ResponseWriter, r *http.Request, p map[string]string) { a.accountUnbind(w, r, p, true) })
	r.Add("POST", "/api/app/settings/account/oa-bind-code", a.accountOaBindCode)
	r.Add("POST", "/api/app/settings/account/deletion-preview", a.deletionPreview)
	r.Add("POST", "/api/app/settings/account/delete", a.accountDeleteExecute)
	// skills 域
	r.Add("POST", "/api/app/skills/install", a.skillsInstall)
	r.Add("POST", "/api/app/skills/uninstall", a.skillsUninstall)
	r.Add("POST", "/api/app/skills/create", a.skillsCreate)
	r.Add("POST", "/api/app/skills/export", a.skillsExport)
	r.Add("POST", "/api/app/skills/ai-tools/status", a.skillsAiToolStatus)
	r.Add("POST", "/api/app/skills/ai-tools/delete", a.skillsAiToolDelete)
	r.Add("POST", "/api/app/skills/procedures/delete", a.skillsProcedureDelete)
	r.Add("POST", "/api/app/skills/recipes/delete", a.skillsRecipeDelete)
	r.Add("POST", "/api/app/skills/import-url", a.skillsImportURL)
	r.Add("POST", "/api/app/skills/market/fetch", a.skillsMarketFetch)
	r.Add("POST", "/api/app/skills/market/install", a.skillsMarketInstall)
	r.Add("POST", "/api/app/skills/market/check-updates", a.skillsMarketCheckUpdates)
	r.Add("POST", "/api/app/skills/procedures/distill", a.proceduresDistill)
	r.Add("POST", "/api/app/skills/procedures/run", a.proceduresRun)
	r.Add("POST", "/api/app/skills/recipes/run-now", a.recipesRunNow)
	r.Add("POST", "/api/app/skills/capability/probe", a.skillsCapabilityProbe)
	// workflows 域
	r.Add("POST", "/api/app/workflows/install", a.wfInstall)
	r.Add("POST", "/api/app/workflows/uninstall", a.wfUninstall)
	r.Add("POST", "/api/app/workflows/enable-routine", a.wfEnableRoutine)
	r.Add("POST", "/api/app/workflows/ledger/write", a.wfLedgerWrite)
	r.Add("POST", "/api/app/workflows/ledger/clear-seen", a.wfLedgerClearSeen)
	r.Add("POST", "/api/app/workflows/persona", a.wfPersona)
	r.Add("POST", "/api/app/workflows/create", a.wfCreate)
	r.Add("POST", "/api/app/workflows/delete", a.wfDelete)
	r.Add("POST", "/api/app/workflows/export", a.wfExport)
	r.Add("POST", "/api/app/workflows/import", a.wfImport)
	r.Add("POST", "/api/app/workflows/start", a.wfStart)
	r.Add("POST", "/api/app/workflows/read-run", a.wfReadRun)
	r.Add("POST", "/api/app/workflows/knowledge/bind", a.wfKnowledgeBind)
	r.Add("POST", "/api/app/workflows/knowledge/set-enabled", a.wfKnowledgeToggle)
	r.Add("POST", "/api/app/workflows/knowledge/remove", a.wfKnowledgeRemove)
	r.Add("POST", "/api/app/workflows/presets/save", a.wfPresetSave)
	r.Add("POST", "/api/app/workflows/presets/toggle", a.wfPresetToggle)
	r.Add("POST", "/api/app/workflows/presets/delete", a.wfPresetDelete)
	r.Add("POST", "/api/app/workflows/presets/dispatch", a.wfPresetDispatch)
	r.Add("POST", "/api/app/workflows/schedules/create", a.wfScheduleCreate)
	r.Add("POST", "/api/app/workflows/schedules/set-model", a.wfScheduleSetModel)
	r.Add("POST", "/api/app/workflows/schedules/toggle", a.wfScheduleToggle)
	r.Add("POST", "/api/app/workflows/schedules/delete", a.wfScheduleDelete)
	r.Add("POST", "/api/app/workflows/schedules/run-now", a.wfScheduleRunNow)
	r.Add("POST", "/api/app/workflows/schedules/skip-today", a.wfScheduleSkipToday)
	r.Add("POST", "/api/app/workflows/health/export-support", a.wfExportSupport)
	// studio 域
	r.Add("GET", "/api/app/studio/overview", a.studioOverview)
	r.Add("POST", "/api/app/studio/human-version", a.studioHumanVersion)
	r.Add("POST", "/api/app/studio/skill-version", a.studioSkillVersion)
	r.Add("POST", "/api/app/studio/restore-version", a.studioRestore)
	r.Add("POST", "/api/app/studio/save-as-sibling", a.studioSibling)
	r.Add("POST", "/api/app/studio/create-draft", a.studioCreateDraft)
	r.Add("POST", "/api/app/studio/adopt-title", a.studioAdoptTitle)
	r.Add("POST", "/api/app/studio/delete-draft", a.studioDeleteDraft)
	r.Add("POST", "/api/app/studio/register-publish", a.studioRegisterPublish)
	r.Add("POST", "/api/app/studio/covers/library/save", a.studioSaveLibraryAsset)
	r.Add("POST", "/api/app/studio/covers/library/delete", a.studioDeleteAsset)
	r.Add("POST", "/api/app/studio/covers/draft", a.studioDraftCovers)
	r.Add("POST", "/api/app/studio/covers/set", a.studioSetDraftCover)
	r.Add("POST", "/api/app/studio/covers/style/list", a.studioStyleList)
	r.Add("POST", "/api/app/studio/covers/style/save", a.studioStyleSave)
	r.Add("POST", "/api/app/studio/covers/style/delete", a.studioStyleDelete)
	r.Add("POST", "/api/app/studio/draft", func(w http.ResponseWriter, r *http.Request, p map[string]string) { a.studioTextLLM(w, r, "draft") })
	r.Add("POST", "/api/app/studio/rewrite", func(w http.ResponseWriter, r *http.Request, p map[string]string) { a.studioTextLLM(w, r, "rewrite") })
	r.Add("POST", "/api/app/studio/coach/optimize", func(w http.ResponseWriter, r *http.Request, p map[string]string) { a.studioTextLLM(w, r, "coach") })
	r.Add("POST", "/api/app/studio/coach/diagnose", func(w http.ResponseWriter, r *http.Request, p map[string]string) {
		a.studioJSONLLM(w, r, "coach-diagnose")
	})
	r.Add("POST", "/api/app/studio/deflavor", func(w http.ResponseWriter, r *http.Request, p map[string]string) { a.studioTextLLM(w, r, "deflavor") })
	r.Add("POST", "/api/app/studio/title-matrix", func(w http.ResponseWriter, r *http.Request, p map[string]string) {
		a.studioJSONLLM(w, r, "title-matrix")
	})
	r.Add("POST", "/api/app/studio/run-skill", a.studioRunSkill)
	r.Add("POST", "/api/app/studio/revise-by-advice", func(w http.ResponseWriter, r *http.Request, p map[string]string) { a.studioTextLLM(w, r, "revise") })
	r.Add("POST", "/api/app/studio/derive", func(w http.ResponseWriter, r *http.Request, p map[string]string) { a.studioTextLLM(w, r, "derive") })
	r.Add("POST", "/api/app/studio/export-deliverable", func(w http.ResponseWriter, r *http.Request, p map[string]string) { a.studioExport(w, r, false) })
	r.Add("POST", "/api/app/studio/export-cards", func(w http.ResponseWriter, r *http.Request, p map[string]string) { a.studioExport(w, r, true) })
	r.Add("POST", "/api/app/studio/illustrations/plan", func(w http.ResponseWriter, r *http.Request, p map[string]string) {
		a.studioJSONLLM(w, r, "illustrations-plan")
	})
	r.Add("POST", "/api/app/studio/illustrations/run", a.studioIllustrationsRun)
	// billing 域（只读已迁，写面 501 闸门）
	r.Add("GET", "/api/app/billing", a.billingGet)
	r.Add("POST", "/api/app/billing/orders", a.billingCreateOrder)
	r.Add("POST", "/api/app/billing/orders/poll", a.billingPollOrder)
	r.Add("POST", "/api/app/billing/orders/mock-pay", a.billingMockPay)
	r.Add("POST", "/api/app/billing/refund-preview", a.billingRefundPreview)
	r.Add("POST", "/api/app/billing/refund", a.billingRefund)
	r.Add("GET", "/healthz", a.health)
	// ── 第一批对外稳定接口 ──
	r.Add("GET", "/api/ingest/version", a.ingestVersion)
	r.Add("GET", "/api/ingest/competitor", a.ingestCompetitorHandshake)
	r.Add("POST", "/api/ingest/competitor", a.ingestCompetitorPost)
	r.Add("GET", "/api/ingest/competitor/list", a.ingestCompetitorList)
	r.Add("GET", "/api/ingest/self/accounts", a.ingestSelfAccounts)
	r.Add("POST", "/api/ingest/self/accounts", a.ingestSelfAccountsPost)
	r.Add("GET", "/api/ingest/tasks", a.ingestTasksGet)
	r.Add("POST", "/api/ingest/tasks", a.ingestTasksPost)
	r.Add("GET", "/api/ingest/executor", a.executorGet)
	r.Add("POST", "/api/ingest/self", a.selfPost)
	r.Add("GET", "/api/ingest/self", a.selfGet)
	r.Add("POST", "/api/ingest/inspiration", a.inspirationPost)
	r.Add("POST", "/api/ingest/analyze", func(w http.ResponseWriter, r *http.Request, p map[string]string) { a.ingestLLM(w, r, "analyze") })
	r.Add("POST", "/api/ingest/assistant", func(w http.ResponseWriter, r *http.Request, p map[string]string) { a.ingestLLM(w, r, "assistant") })
	r.Add("POST", "/api/ingest/questions", func(w http.ResponseWriter, r *http.Request, p map[string]string) { a.ingestLLM(w, r, "questions") })
	r.Add("GET", "/api/ingest/parser", a.parserGet)
	r.Add("POST", "/api/ingest/parser", a.parserPost)
	r.Add("GET", "/api/ingest/recipe", a.recipeGet)
	r.Add("POST", "/api/ingest/recipe", a.recipePost)
	r.Add("GET", "/api/publish/tasks", a.publishTasks)
	r.Add("GET", "/api/publish/tasks/peek", a.publishTasksPeek)
	r.Add("POST", "/api/publish/receipt", a.publishReceipt)
	r.Add("GET", "/api/v1/runs", a.v1RunsList)
	r.Add("POST", "/api/v1/runs", a.v1RunsCreate)
	r.Add("GET", "/api/v1/runs/{id}", a.v1RunGetReal)
	r.Add("DELETE", "/api/v1/runs/{id}", a.v1RunDeleteReal)
	r.Add("POST", "/api/v1/runs/{id}/decide", a.v1RunDecide)
	r.Add("POST", "/api/v1/runs/{id}/notes", a.v1RunNote)
	r.Add("GET", "/api/v1/browser-tasks/{id}", a.v1BrowserTaskGet)
	r.Add("POST", "/api/v1/browser-tasks", a.v1BrowserTasksPost)
	r.Add("GET", "/api/v1/browser-tasks", a.v1BrowserTasksGet)
	// 支付回调 / bot webhook / SSE：框架已注册，业务未迁先 fail-closed stub（绝不假装验签/兑现成功）
	r.Add("POST", "/api/pay/notify", a.payNotify)
	r.Add("POST", "/api/pay/refund-notify", a.refundNotify)
	r.Add("POST", "/api/track", a.trackPost)
	r.Add("POST", "/api/legal/data-removal", a.legalDataRemovalPost)
	r.Add("GET", "/hotlists", a.hotlistsPage)
	r.Add("GET", "/api/app/me", a.meGet)
	r.Add("GET", "/api/app/settings", a.settingsMainGet)
	r.Add("GET", "/api/app/settings/keys", a.settingsKeysGet)
	r.Add("GET", "/api/app/settings/account", a.settingsAccountGet)
	r.Add("GET", "/app-spa/settings", a.spaSettingsPage)
	r.Add("GET", "/app-spa/settings/keys", a.spaSettingsSubPage)
	r.Add("GET", "/app-spa/billing", a.spaBillingPage)
	r.Add("GET", "/app-spa/notifications", a.spaNotificationsPage)
	r.Add("GET", "/app-spa/members", a.spaMembersPage)
	r.Add("GET", "/app-spa/topics", a.spaTopicsPage)
	r.Add("GET", "/app-spa/data", a.spaDataPage)
	r.Add("GET", "/app-spa/studio", a.spaStudioPage)
	r.Add("GET", "/app-spa/battle", a.spaSmallPage)
	r.Add("GET", "/app-spa/runs", a.spaSmallPage)
	r.Add("GET", "/app-spa/workflows", a.spaSmallPage)
	r.Add("GET", "/api/app/battle/overview", a.battleOverview)
	r.Add("GET", "/api/app/runs/overview", a.runsOverview)
	r.Add("POST", "/api/app/runs/note", a.runsNote)
	r.Add("POST", "/api/app/runs/decide", a.runsDecide)
	r.Add("POST", "/api/app/runs/cancel", a.runsCancel)
	r.Add("POST", "/api/app/assistant/start", a.assistantStart)
	r.Add("GET", "/api/app/workflows/overview", a.workflowsOverview)
	r.Add("GET", "/api/app/publish", a.publishOverview)
	r.Add("GET", "/api/app/publish/overview", a.publishOverview)
	r.Add("POST", "/api/app/publish/task-receipt", a.publishTaskReceipt)
	r.Add("POST", "/api/app/publish/plans/create", a.publishPlanCreate)
	r.Add("POST", "/api/app/publish/adapt", a.publishAdapt)
	r.Add("POST", "/api/app/publish/plans/read", a.publishPlanRead)
	r.Add("POST", "/api/app/publish/api-run", a.publishAPIRun)
	r.Add("GET", "/app-spa/publish", a.spaPublishPage)
	r.Add("GET", "/api/app/competitors", a.competitorsOverview)
	r.Add("GET", "/api/app/competitors/overview", a.competitorsOverview)
	r.Add("POST", "/api/app/competitors/add", a.competitorsAdd)
	r.Add("POST", "/api/app/competitors/remove", a.competitorsRemove)
	r.Add("POST", "/api/app/competitors/crawl", a.competitorsCrawlGate)
	r.Add("POST", "/api/app/competitors/import-wechat", a.competitorsImportWechat)
	r.Add("GET", "/app-spa/competitors", a.spaCompetitorsPage)
	r.Add("GET", "/api/app/persona", a.personaOverview)
	r.Add("GET", "/api/app/persona/overview", a.personaOverview)
	r.Add("POST", "/api/app/persona/save", a.personaSave)
	r.Add("POST", "/api/app/persona/ask-questions", a.personaAskQuestions)
	r.Add("POST", "/api/app/persona/expand", a.personaExpand)
	r.Add("POST", "/api/app/persona/analyze-style", a.personaAnalyzeStyle)
	r.Add("POST", "/api/app/persona/optimize", a.personaOptimize)
	r.Add("POST", "/api/app/persona/coldstart-seed", a.personaColdStartSeed)
	r.Add("GET", "/api/app/persona/injection", a.personaInjection)
	r.Add("POST", "/api/app/persona/rollback", a.personaRollback)
	r.Add("POST", "/api/app/persona/memory/add", a.personaMemoryAdd)
	r.Add("POST", "/api/app/persona/memory/update", a.personaMemoryUpdate)
	r.Add("POST", "/api/app/persona/memory/delete", a.personaMemoryDelete)
	r.Add("POST", "/api/app/persona/learn-samples", a.personaLearnSamples)
	r.Add("POST", "/api/app/persona/coldstart", a.personaColdStartSeed)
	r.Add("POST", "/api/app/persona/optimize-memory", a.personaOptimize)
	r.Add("POST", "/api/app/toolkit/hooks", a.toolkitHooks)
	r.Add("POST", "/api/app/toolkit/teardown", a.toolkitTeardown)
	r.Add("POST", "/api/app/toolkit/calendar", a.toolkitCalendar)
	r.Add("GET", "/app-spa/persona", a.spaPersonaPage)
	r.Add("GET", "/api/app/ops/overview", a.opsOverview)
	r.Add("GET", "/api/app/ops/tenants", a.opsTenantsPage)
	r.Add("GET", "/api/app/ops/ai", a.opsAIPage)
	r.Add("GET", "/api/app/ops/growth", a.opsGrowthPage)
	r.Add("GET", "/api/app/ops/health", a.opsHealthPage)
	r.Add("GET", "/api/app/ops/parser", a.opsParserPage)
	r.Add("GET", "/api/app/ops/audit", a.opsAuditPage)
	r.Add("POST", "/api/app/ops/tenant/plan", a.opsSetPlan)
	r.Add("POST", "/api/app/ops/tenant/suspend", a.opsSuspend)
	r.Add("POST", "/api/app/ops/tenant/resume", a.opsResume)
	r.Add("POST", "/api/app/ops/member/platform-admin", a.opsSetPlatformAdminMember)
	r.Add("POST", "/api/app/ops/provider/create", a.opsProviderCreate)
	r.Add("POST", "/api/app/ops/provider/delete", a.opsProviderDelete)
	r.Add("POST", "/api/app/ops/provider/toggle", a.opsProviderToggle)
	r.Add("POST", "/api/app/ops/provider/routing", a.opsSetRouting)
	r.Add("POST", "/api/app/ops/provider/test", a.opsProviderTestGate)
	r.Add("POST", "/api/app/ops/provider/platform-test", a.opsPlatformTestGate)
	r.Add("POST", "/api/app/ops/ai-config/save", a.opsSaveAiConfig)
	r.Add("POST", "/api/app/ops/rule/activate", a.opsRuleActivate)
	r.Add("POST", "/api/app/ops/rule/rollback", a.opsRuleRollback)
	r.Add("POST", "/api/app/ops/rule/propose", a.opsRuleProposeGate)
	r.Add("POST", "/api/app/ops/parser/propose-diagnose", a.opsProposeDiagnoseGate)
	r.Add("POST", "/api/app/ops/incident/ignore", a.opsIncidentIgnore)
	r.Add("GET", "/app-spa/ops", a.spaOpsPage)
	r.Add("GET", "/api/app/assistant/overview", a.assistantOverview)
	r.Add("GET", "/app-spa/assistant", a.spaAssistantPage)
	r.Add("GET", "/api/app/public/hot", a.publicHotJSON)
	r.Add("GET", "/api/app/compliance", a.complianceOverview)
	r.Add("GET", "/api/app/compliance/overview", a.complianceOverview)
	r.Add("POST", "/api/app/compliance/check", a.complianceCheck)
	r.Add("POST", "/api/app/compliance/rewrite", a.complianceRewrite)
	r.Add("POST", "/api/app/compliance/words/add", a.complianceWordAdd)
	r.Add("POST", "/api/app/compliance/words/remove", a.complianceWordRemove)
	r.Add("POST", "/api/app/compliance/words/toggle", a.complianceWordToggle)
	r.Add("POST", "/api/app/compliance/feedback/submit", a.complianceFeedbackSubmit)
	r.Add("POST", "/api/app/compliance/feedback/resolve", a.complianceFeedbackResolve)
	r.Add("GET", "/app-spa/compliance", a.spaCompliancePage)
	r.Add("GET", "/api/app/feedback/info", a.feedbackInfo)
	r.Add("GET", "/app-spa/feedback", a.spaFeedbackPage)
	r.Add("GET", "/api/app/help/index", a.helpIndex)
	r.Add("GET", "/app-spa/help", a.spaHelpPage)
	r.Add("GET", "/api/app/images/overview", a.imagesOverview)
	r.Add("POST", "/api/app/images/pin", a.imagesPin)
	r.Add("POST", "/api/app/images/delete", a.imagesDelete)
	r.Add("POST", "/api/app/images/generate", a.imagesGenerate)
	r.Add("POST", "/api/app/library/add", a.libraryAdd)
	r.Add("POST", "/api/app/library/clip", a.libraryClip)
	r.Add("POST", "/api/app/library/mine-questions", a.libraryMineQuestions)
	r.Add("POST", "/api/app/library/archive", a.librarySetState("archived", false))
	r.Add("POST", "/api/app/library/adopt", a.librarySetState("adopted", false))
	r.Add("POST", "/api/app/library/restore", a.librarySetState("open", true))
	r.Add("POST", "/api/app/library/delete", a.libraryDelete)
	r.Add("GET", "/api/app/library/overview", a.libraryOverview)
	r.Add("GET", "/api/app/material/overview", a.materialOverview)
	r.Add("POST", "/api/app/material/create", a.materialCreate)
	r.Add("POST", "/api/app/material/update", a.materialUpdate)
	r.Add("POST", "/api/app/material/delete", a.materialDelete)
	r.Add("GET", "/app-spa/images", a.spaMediaPage)
	r.Add("GET", "/app-spa/library", a.spaMediaPage)
	r.Add("GET", "/app-spa/material", a.spaMediaPage)
	r.Add("GET", "/api/app/onboarding/overview", a.onboardingOverview)
	r.Add("POST", "/api/app/onboarding/profile", a.onboardingProfile)
	r.Add("POST", "/api/app/onboarding/suggest", a.onboardingSuggest)
	r.Add("POST", "/api/app/onboarding/competitors", a.onboardingCompetitors)
	r.Add("POST", "/api/app/onboarding/generate", a.onboardingGenerate)
	r.Add("POST", "/api/app/onboarding/collect-self", a.onboardingCollectSelf)
	r.Add("POST", "/api/app/onboarding/readiness", a.onboardingReadiness)
	r.Add("GET", "/api/app/skills/overview", a.skillsOverview)
	r.Add("GET", "/api/app/skills/abilities", a.skillsAbilities)
	r.Add("GET", "/app-spa/onboarding", a.spaStartPage)
	r.Add("GET", "/app-spa/skills", a.spaStartPage)
	r.Add("GET", "/api/app/home/overview", a.homeOverview)
	r.Add("POST", "/api/app/home/tasks/add", a.homeTaskAdd)
	r.Add("POST", "/api/app/home/tasks/toggle", a.homeTaskToggle)
	r.Add("GET", "/app-spa/home", a.spaHomePage)
	r.Add("GET", "/app-spa/settings/account", a.spaSettingsSubPage)
	r.Add("GET", "/topics-today", a.topicsTodayPage)
	r.Add("GET", "/llms.txt", a.llmsTxtGet)
	r.Add("GET", "/indexnow-key.txt", a.indexNowKeyGet)
	r.Add("GET", "/favicon.ico", a.faviconGet)
	r.Add("GET", "/icon.png", a.faviconGet)
	r.Add("GET", "/apple-icon.png", a.faviconGet)
	r.Add("GET", "/apple-touch-icon.png", a.faviconGet)
	r.Add("GET", "/apple-touch-icon-precomposed.png", a.faviconGet)
	r.Add("GET", "/favicon.png", a.faviconGet)
	r.Add("GET", "/inspiration", redirectFixed("/topics?view=inspiration"))
	r.Add("GET", "/advisor", redirectFixed("/topics?view=advisor"))
	r.Add("GET", "/genes", redirectFixed("/data?view=genes"))
	// 登录 / 注册 / 退出 / 首启向导 / 多账号管理
	r.Add("GET", "/api/app/auth/info", a.authInfo)
	r.Add("POST", "/api/app/auth/request-code", a.authRequestCode)
	r.Add("POST", "/api/app/auth/verify-code", a.authVerifyCode)
	r.Add("POST", "/api/app/auth/guest", a.authGuest)
	r.Add("POST", "/api/app/auth/password", a.authPassword)
	r.Add("POST", "/api/app/auth/logout", a.authLogout)
	r.Add("POST", "/api/app/auth/demo-exit", a.authLogout)
	r.Add("GET", "/login", a.spaLogin)
	r.Add("GET", "/app-spa/login", a.spaLogin)
	r.Add("GET", "/api/app/setup/status", a.setupStatus)
	r.Add("POST", "/api/app/setup/check-token", a.setupCheckToken)
	r.Add("POST", "/api/app/setup/complete", a.setupComplete)
	r.Add("GET", "/setup", a.spaSetup)
	r.Add("GET", "/app-spa/setup", a.spaSetup)
	r.Add("POST", "/api/app/accounts/switch", a.accountSwitch)
	r.Add("POST", "/api/app/account/switch", a.accountSwitch)
	r.Add("POST", "/api/app/accounts/create", a.accountCreate)
	r.Add("POST", "/api/app/accounts/update", a.accountUpdate)
	r.Add("POST", "/api/app/accounts/archive", a.accountArchive)
	r.Add("POST", "/api/app/accounts/restore", a.accountRestore)
	r.Add("POST", "/api/app/accounts/inventory", a.accountInventory)
	r.Add("POST", "/api/app/accounts/merge", a.accountMerge)
	r.Add("POST", "/api/app/accounts/delete", a.accountDelete)
	// 正式页面路由直达（无 /app-spa 前缀时由 Go 自身提供页面并执行服务端会话检查）
	r.Add("GET", "/", a.spaHomePage)
	r.Add("GET", "/pricing", a.spaSmallPage)
	r.Add("GET", "/legal/privacy", a.spaSmallPage)
	r.Add("GET", "/legal/terms", a.spaSmallPage)
	r.Add("GET", "/legal/payment", a.spaSmallPage)
	r.Add("GET", "/legal/data-request", a.spaSmallPage)
	r.Add("GET", "/settings", a.pageSPA(a.spaSettingsPage))
	r.Add("GET", "/settings/keys", a.pageSPA(a.spaSettingsSubPage))
	r.Add("GET", "/settings/account", a.pageSPA(a.spaSettingsSubPage))
	r.Add("GET", "/billing", a.pageSPA(a.spaBillingPage))
	r.Add("GET", "/notifications", a.pageSPA(a.spaNotificationsPage))
	r.Add("GET", "/members", a.pageSPA(a.spaMembersPage))
	r.Add("GET", "/topics", a.pageSPA(a.spaTopicsPage))
	r.Add("GET", "/data", a.pageSPA(a.spaDataPage))
	r.Add("GET", "/studio", a.pageSPA(a.spaStudioPage))
	r.Add("GET", "/toolkit", a.pageSPA(a.spaStudioPage))
	r.Add("GET", "/battle", a.pageSPA(a.spaSmallPage))
	r.Add("GET", "/desktop", a.pageSPA(a.spaSmallPage))
	r.Add("GET", "/extension", a.pageSPA(a.spaSmallPage))
	r.Add("GET", "/overview", a.pageSPA(a.spaSmallPage))
	r.Add("GET", "/runs", a.pageSPA(a.spaSmallPage))
	r.Add("GET", "/workflows", a.pageSPA(a.spaSmallPage))
	r.Add("GET", "/publish", a.pageSPA(a.spaPublishPage))
	r.Add("GET", "/competitors", a.pageSPA(a.spaCompetitorsPage))
	r.Add("GET", "/persona", a.pageSPA(a.spaPersonaPage))
	r.Add("GET", "/ops", a.pageSPA(a.spaOpsPage))
	r.Add("GET", "/ops/tenants", a.pageSPA(a.spaOpsPage))
	r.Add("GET", "/ops/ai", a.pageSPA(a.spaOpsPage))
	r.Add("GET", "/ops/growth", a.pageSPA(a.spaOpsPage))
	r.Add("GET", "/ops/health", a.pageSPA(a.spaOpsPage))
	r.Add("GET", "/ops/parser", a.pageSPA(a.spaOpsPage))
	r.Add("GET", "/ops/audit", a.pageSPA(a.spaOpsPage))
	r.Add("GET", "/assistant", a.pageSPA(a.spaAssistantPage))
	r.Add("GET", "/compliance", a.pageSPA(a.spaCompliancePage))
	r.Add("GET", "/feedback", a.pageSPA(a.spaFeedbackPage))
	r.Add("GET", "/help", a.pageSPA(a.spaHelpPage))
	r.Add("GET", "/images", a.pageSPA(a.spaMediaPage))
	r.Add("GET", "/library", a.pageSPA(a.spaMediaPage))
	r.Add("GET", "/material", a.pageSPA(a.spaMediaPage))
	r.Add("GET", "/onboarding", a.pageSPA(a.spaStartPage))
	r.Add("GET", "/skills", a.pageSPA(a.spaStartPage))
	r.Add("GET", "/api/runs/active", a.runsActive)
	r.Add("GET", "/api/media/{id}", a.mediaGet)
	r.Add("GET", "/api/account/export", a.accountExport)
	r.Add("GET", "/api/browser-op/relay", a.browserOpRelayGet)
	r.Add("POST", "/api/browser-op/relay", a.browserOpRelayPost)
	r.Add("POST", "/api/internal/pay/refund", a.internalPayRefund)
	for _, p := range []string{"feishu", "dingtalk", "wecom", "wechat-kf"} {
		r.Add("POST", "/api/bot/"+p+"/events/{key}", a.botWebhook)
		r.Add("GET", "/api/bot/"+p+"/events/{key}", a.botWebhook)
	}
	r.Add("POST", "/api/chat/stream", a.chatStream)
	r.Add("POST", "/api/studio/draft/stream", a.draftStream)
	r.Add("POST", "/api/cover/generate", a.coverGenerate)
	r.Add("POST", "/api/video/analyze", a.videoAnalyze)
	return r
}
func (a *App) health(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	healthy := true
	checks := map[string]any{}
	if err := a.Store.Ping(r.Context()); err != nil {
		checks["db"] = "fail: " + truncate(err.Error(), 80)
		healthy = false
	} else {
		checks["db"] = "ok"
	}
	checks["queue"] = map[bool]string{true: "bullmq", false: "inprocess"}[os.Getenv("BEACON_QUEUE") == "bullmq"]
	// 与 Next health 详情同字段（切流后运维看板不缺项）：scheduler 现由 Go worker 承接。
	checks["scheduler"] = "go-worker"
	checks["llm"] = map[bool]string{true: "configured", false: "mock"}[os.Getenv("BEACON_DEFAULT_LLM_API_KEY") != ""]
	hotSource := "mock"
	if a.Cfg.DailyHotBaseURL != "" {
		hotSource = "dailyhot"
	} else if !a.Cfg.Hot60sDisabled {
		hotSource = "60s"
	}
	checks["hotSource"] = hotSource
	checks["env"] = a.Cfg.Env
	if checks["env"] == "" {
		checks["env"] = "unknown"
	}
	status := "ok"
	code := 200
	if !healthy {
		status = "degraded"
		code = 503
	}
	detail := false
	if a.Cfg.HealthToken == "" {
		detail = a.Cfg.Env == "dev"
	} else {
		detail = auth.TimingSafeEqual(r.Header.Get("x-beacon-health-token"), a.Cfg.HealthToken) || auth.TimingSafeEqual(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "), a.Cfg.HealthToken)
	}
	body := map[string]any{"status": status, "ts": time.Now().UTC().Format(time.RFC3339)}
	if detail {
		body["checks"] = checks
	}
	httpx.JSON(w, code, body)
}
func truncate(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}
func (a *App) ingestVersion(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	httpx.CORS(w)
	w.Header().Set("Cache-Control", "no-store")
	// 读 public/downloads/downloads.manifest.json（与 TS readDownloadsManifest 同源），不存在则字段为 null。
	var m map[string]any
	data, err := os.ReadFile(filepath.Join(a.Cfg.DownloadsDir, "downloads.manifest.json"))
	if err == nil {
		_ = json.Unmarshal(data, &m)
	}
	get := func(k string) any {
		if m == nil {
			return nil
		}
		return m[k]
	}
	httpx.JSON(w, 200, map[string]any{"ok": true, "latest": get("version"), "zipUrl": get("zip"), "latestUrl": get("latest"), "sha256": get("sha256"), "sizeKB": get("sizeKB"), "storeUrl": "", "storeVersion": nil})
}
func (a *App) requireIngest(w http.ResponseWriter, r *http.Request) (*store.IngestAuth, bool) {
	au, err := a.Auth.Ingest(r.Context(), r)
	if err != nil {
		httpx.CORS(w)
		httpx.JSON(w, 401, map[string]any{"ok": false, "error": auth.IngestTokenInvalid})
		return nil, false
	}
	return au, true
}
func (a *App) requireBearer(w http.ResponseWriter, r *http.Request) (*store.APIPrincipal, bool) {
	if !a.Cfg.APIEnabled() {
		httpx.JSON(w, 404, map[string]any{"ok": false, "error": "Not Found"})
		return nil, false
	}
	p, err := a.Auth.Bearer(r.Context(), r)
	if err != nil {
		httpx.JSON(w, 401, map[string]any{"ok": false, "error": "令牌无效或已吊销"})
		return nil, false
	}
	return p, true
}
func (a *App) ingestCompetitorHandshake(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	au, ok := a.requireIngest(w, r)
	if !ok {
		return
	}
	httpx.CORS(w)
	httpx.JSON(w, 200, map[string]any{"ok": true, "workspace": au.Workspace.Name})
}

var collectablePlatforms = map[string]bool{"bilibili": true, "douyin": true, "xiaohongshu": true, "x": true, "youtube": true, "tiktok": true}

func (a *App) ingestCompetitorList(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	au, ok := a.requireIngest(w, r)
	if !ok {
		return
	}
	rows, err := a.Store.ListCompetitors(r.Context(), au.Workspace.ID)
	if err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
		return
	}
	if rows == nil {
		rows = []store.Competitor{}
	}
	for i := range rows {
		rows[i].Collectable = collectablePlatforms[rows[i].Platform]
	}
	httpx.CORS(w)
	httpx.JSON(w, 200, map[string]any{"ok": true, "workspace": au.Workspace.Name, "competitors": rows})
}
func (a *App) ingestSelfAccounts(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	au, ok := a.requireIngest(w, r)
	if !ok {
		return
	}
	rows, err := a.Store.ListAccounts(r.Context(), au.Workspace.ID)
	if err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
		return
	}
	if rows == nil {
		rows = []store.Account{}
	}
	httpx.CORS(w)
	httpx.JSON(w, 200, map[string]any{"ok": true, "workspace": au.Workspace.Name, "accounts": rows})
}
func (a *App) ingestTasksGet(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	au, ok := a.requireIngest(w, r)
	if !ok {
		return
	}
	claimer := "legacy"
	if au.TokenID != nil {
		claimer = *au.TokenID
	}
	kinds := auth.ParseKinds(r.Header.Get(auth.IngestKindsHeader), BrowserKinds)
	t, err := a.Store.ClaimBrowserTask(r.Context(), au.Workspace.ID, claimer, kinds)
	if err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
		return
	}
	if t == nil {
		httpx.JSON(w, 200, map[string]any{"ok": true, "task": nil, "supports": []string{}})
		return
	}
	httpx.JSON(w, 200, map[string]any{"ok": true, "task": t, "supports": []string{}})
}

var BrowserKinds = map[string]bool{"collect_competitor": true, "collect_self_profile": true, "collect_self_backend": true, "collect_self_recipe": true, "collect_competitor_recipe": true, "open_and_read": true}

func (a *App) publishTasks(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	a.publishTasksResp(w, r, true)
}
func (a *App) publishTasksPeek(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	a.publishTasksResp(w, r, false)
}
func (a *App) publishTasksResp(w http.ResponseWriter, r *http.Request, claim bool) {
	au, ok := a.requireIngest(w, r)
	if !ok {
		return
	}
	claimer := "legacy"
	if au.TokenID != nil {
		claimer = *au.TokenID
	}
	var (
		rows []store.PublishTask
		err  error
	)
	if claim {
		rows, err = a.Store.ClaimPublishTasks(r.Context(), au.Workspace.ID, claimer, r.URL.Query().Get("platform"), 20)
	} else {
		rows, err = a.Store.PeekPublishTasks(r.Context(), au.Workspace.ID, r.URL.Query().Get("platform"), 20)
	}
	if err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
		return
	}
	type out struct {
		ID           string   `json:"id"`
		Platform     string   `json:"platform"`
		Status       string   `json:"status"`
		Title        string   `json:"title"`
		Content      string   `json:"content"`
		Tags         []string `json:"tags"`
		Topics       []string `json:"topics"`
		FirstComment string   `json:"firstComment"`
		Style        string   `json:"style,omitempty"`
		CoverURL     string   `json:"coverUrl,omitempty"`
		CoverRatio   string   `json:"coverRatio,omitempty"`
		CoverFormat  string   `json:"coverFormat,omitempty"`
	}
	list := []out{}
	for _, t := range rows {
		var ex struct {
			Tags         []string `json:"tags"`
			Topics       []string `json:"topics"`
			FirstComment string   `json:"firstComment"`
			Style        string   `json:"style"`
			CoverURL     string   `json:"coverUrl"`
			CoverRatio   string   `json:"coverRatio"`
			CoverFormat  string   `json:"coverFormat"`
		}
		_ = json.Unmarshal([]byte(t.Extra), &ex)
		if ex.Tags == nil {
			ex.Tags = []string{}
		}
		if ex.Topics == nil {
			ex.Topics = []string{}
		}
		list = append(list, out{t.ID, t.Platform, t.Status, t.Title, t.Content, ex.Tags, ex.Topics, ex.FirstComment, ex.Style, ex.CoverURL, ex.CoverRatio, ex.CoverFormat})
	}
	httpx.CORS(w)
	httpx.JSON(w, 200, map[string]any{"ok": true, "tasks": list})
}
func (a *App) publishReceipt(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	au, ok := a.requireIngest(w, r)
	if !ok {
		return
	}
	var body struct {
		TaskID string  `json:"taskId"`
		Status string  `json:"status"`
		URL    *string `json:"url"`
		Error  *string `json:"error"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.TaskID == "" || !(body.Status == "filled" || body.Status == "published" || body.Status == "failed" || body.Status == "skipped") {
		httpx.CORS(w)
		httpx.JSON(w, 400, map[string]any{"ok": false, "error": "回执格式不对"})
		return
	}
	if err := a.Store.ApplyPublishReceipt(r.Context(), au.Workspace.ID, body.TaskID, body.Status, body.URL, body.Error); err != nil {
		httpx.CORS(w)
		httpx.JSON(w, 404, map[string]any{"ok": false, "error": "任务不存在"})
		return
	}
	httpx.CORS(w)
	httpx.JSON(w, 200, map[string]any{"ok": true, "warnings": []string{}})
}
func (a *App) v1RunsList(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	p, ok := a.requireBearer(w, r)
	if !ok {
		return
	}
	limit := 10
	rows, err := a.Store.ListRuns(r.Context(), p.WorkspaceID, limit)
	if err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
		return
	}
	type out struct {
		RunID     string  `json:"runId"`
		Goal      string  `json:"goal"`
		Status    string  `json:"status"`
		Answer    *string `json:"answer"`
		Error     *string `json:"error"`
		CreatedAt string  `json:"createdAt"`
	}
	list := []out{}
	for _, x := range rows {
		ans := x.Answer
		if ans != nil && len(*ans) > 200 {
			s := (*ans)[:200] + "…"
			ans = &s
		}
		list = append(list, out{x.ID, x.Goal, x.Status, ans, x.Error, x.CreatedAt.UTC().Format(time.RFC3339)})
	}
	httpx.JSON(w, 200, map[string]any{"ok": true, "runs": list})
}
func (a *App) v1RunGet(w http.ResponseWriter, r *http.Request, params map[string]string) {
	p, ok := a.requireBearer(w, r)
	if !ok {
		return
	}
	run, err := a.Store.GetRun(r.Context(), p.WorkspaceID, params["id"])
	if err != nil || run == nil {
		httpx.JSON(w, 404, map[string]any{"ok": false, "error": "运行不存在"})
		return
	}
	httpx.JSON(w, 200, map[string]any{"ok": true, "runId": run.ID, "status": run.Status, "answer": run.Answer, "error": run.Error, "steps": []any{}})
}
func (a *App) v1RunDelete(w http.ResponseWriter, r *http.Request, params map[string]string) {
	p, ok := a.requireBearer(w, r)
	if !ok {
		return
	}
	run, err := a.Store.CancelRun(r.Context(), p.WorkspaceID, params["id"])
	if err != nil || run == nil {
		httpx.JSON(w, 404, map[string]any{"ok": false, "error": "运行不存在"})
		return
	}
	httpx.JSON(w, 200, map[string]any{"ok": true, "runId": run.ID, "status": run.Status})
}
func (a *App) v1BrowserTaskGet(w http.ResponseWriter, r *http.Request, params map[string]string) {
	p, ok := a.requireBearer(w, r)
	if !ok {
		return
	}
	t, err := a.Store.GetBrowserTask(r.Context(), p.WorkspaceID, params["id"])
	if err != nil || t == nil {
		httpx.JSON(w, 404, map[string]any{"ok": false, "error": "任务不存在或不属于这个工作区"})
		return
	}
	httpx.JSON(w, 200, map[string]any{"ok": true, "taskId": t.ID, "kind": t.Kind, "label": t.Kind, "status": t.Status, "origin": t.Origin, "result": t.Result, "error": t.Error, "createdAt": t.CreatedAt.UTC().Format(time.RFC3339), "updatedAt": t.UpdatedAt.UTC().Format(time.RFC3339), "expiresAt": t.ExpiresAt.UTC().Format(time.RFC3339)})
}
