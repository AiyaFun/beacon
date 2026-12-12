package api

// 后台 SPA 样板静态壳（轮4）：Go 直出单文件页面，数据全走 /api/app REST。
// 这是「静态托管 + 会话校验 + 前端守卫」的基础设施验证，不是正式设置页：
// /settings 流量本轮不切，逐卡缺口见 docs/页面Go承接方案.md。

import (
	_ "embed"
	"net/http"
	"strings"
)

//go:embed spa_settings.html
var spaSettingsHTML string

//go:embed spa_billing.html
var spaBillingHTML string

//go:embed spa_notifications.html
var spaNotificationsHTML string

//go:embed spa_members.html
var spaMembersHTML string

//go:embed spa_topics.html
var spaTopicsHTML string

//go:embed spa_data.html
var spaDataHTML string

//go:embed spa_studio.html
var spaStudioHTML string

//go:embed spa_small.html
var spaSmallHTML string

//go:embed spa_publish.html
var spaPublishHTML string

//go:embed spa_competitors.html
var spaCompetitorsHTML string

//go:embed spa_persona.html
var spaPersonaHTML string

//go:embed spa_ops.html
var spaOpsHTML string

//go:embed spa_assistant.html
var spaAssistantHTML string

//go:embed spa_compliance.html
var spaComplianceHTML string

//go:embed spa_feedback.html
var spaFeedbackHTML string

//go:embed spa_help.html
var spaHelpHTML string

//go:embed spa_media.html
var spaMediaHTML string

//go:embed spa_start.html
var spaStartHTML string

//go:embed spa_home.html
var spaHomeHTML string

func (a *App) spaSettingsPage(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	serveSPA(w, r, spaSettingsHTML)
}

// spaSettingsSubPage 与样板主页同壳（页内按 pathname 切视图）。
func (a *App) spaSettingsSubPage(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	a.spaSettingsPage(w, r, nil)
}

func (a *App) spaBillingPage(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	serveSPA(w, r, spaBillingHTML)
}

func (a *App) spaNotificationsPage(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	serveSPA(w, r, spaNotificationsHTML)
}

func (a *App) spaMembersPage(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	serveSPA(w, r, spaMembersHTML)
}

func (a *App) spaTopicsPage(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	serveSPA(w, r, spaTopicsHTML)
}

func (a *App) spaDataPage(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	serveSPA(w, r, spaDataHTML)
}

func (a *App) spaFeedbackPage(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	serveSPA(w, r, spaFeedbackHTML)
}

func (a *App) spaHomePage(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	serveSPA(w, r, spaHomeHTML)
}

func (a *App) spaStartPage(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	html := spaStartHTML
	if strings.Contains(r.URL.Path, "skills") {
		// 技能视图与旧版一致：页首不留样板说明（向导视图仍用原文，故只在技能路由剥离）。
		html = strings.Replace(html, `<p class="sub">样板页（Go SPA）：开场读面已迁（向导动作见未迁说明）；技能页接既有安装/卸载端点，执行走既有 Go 口径。此页不接管正式流量。</p>`, `<p class="sub"></p>`, 1)
	}
	serveSPA(w, r, html)
}

func (a *App) spaMediaPage(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	serveSPA(w, r, spaMediaHTML)
}

func (a *App) spaHelpPage(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	serveSPA(w, r, spaHelpHTML)
}

func (a *App) spaCompliancePage(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	serveSPA(w, r, spaComplianceHTML)
}

func (a *App) spaAssistantPage(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	serveSPA(w, r, spaAssistantHTML)
}

func (a *App) spaOpsPage(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	serveSPA(w, r, spaOpsHTML)
}

func (a *App) spaPersonaPage(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	serveSPA(w, r, spaPersonaHTML)
}

func (a *App) spaCompetitorsPage(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	serveSPA(w, r, spaCompetitorsHTML)
}

func (a *App) spaPublishPage(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	serveSPA(w, r, spaPublishHTML)
}

func (a *App) spaSmallPage(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	serveSPA(w, r, spaSmallHTML)
}

func (a *App) spaStudioPage(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	serveSPA(w, r, spaStudioHTML)
}
