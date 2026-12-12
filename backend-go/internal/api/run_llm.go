package api

// workflows/start 与 studio/run-skill 的运行面接线：
// 编排（建运行/逐步/失败即停/落日志）与技能引擎（skillrun）均已迁，
// 步骤引擎按 kind 接线：skill 步走 skillrun（llm 上游层），其余 kind 回明确未迁错误并如实停步；
// 无可用模型渠道且模板含需模型步时仍 501，绝不假装跑完。publish 步只建计划（执行器契约）。

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"iyunci.cn/beacon/internal/httpx"
	"iyunci.cn/beacon/internal/llm"
	"iyunci.cn/beacon/internal/skillrun"
	"iyunci.cn/beacon/internal/store"
	"iyunci.cn/beacon/internal/workflow"
)

// workflowExecutorOverride 供测试注入 fake 执行器；生产恒 nil → 用默认按 kind 接线。
var workflowExecutorOverride workflow.StepExecutor

// skillRunnerFor 组装技能引擎（llm 上游层 fake 可验）。
func (a *App) skillRunnerFor(ctx context.Context, s *store.Session) (*skillrun.Runner, bool) {
	upstream, ready := a.llmGatewayFor(ctx, s)
	if !ready {
		return nil, false
	}
	skills, ok := a.Store.(store.SkillsStore)
	if !ok {
		return nil, false
	}
	return &skillrun.Runner{
		GetSkill:  skills.GetSkill,
		Installed: skills.SkillInstalled,
		Complete: func(c context.Context, system, user string) (string, bool, error) {
			text, err := upstream.Complete(c, llm.Request{
				Fn: "generation", Temperature: 0.5,
				Messages: []llm.Message{{Role: "system", Content: system}, {Role: "user", Content: user}},
			})
			return text, false, err
		},
	}, true
}

// studioRunSkill 对位 actRunSkill（文本技能）：草稿最新版正文 + 账号上下文 → skillrun → 结果整形回。
func (a *App) studioRunSkill(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireAction(w, s, "content.create") {
		return
	}
	var body struct {
		DraftID string `json:"draftId"`
		SkillID string `json:"skillId"`
		Brief   string `json:"brief"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	ss, ok := a.studioStore(w)
	if !ok {
		return
	}
	draft, _ := ss.DraftByAccount(r.Context(), s.AccountID, body.DraftID)
	if draft == nil {
		studioFail(w, "草稿不存在")
		return
	}
	_, content, found, _ := ss.LastVersion(r.Context(), draft.ID)
	if !found || strings.TrimSpace(content) == "" {
		studioFail(w, "这份草稿还没有正文，先点「AI 生成初稿」或改写一版内容")
		return
	}
	runner, ready := a.skillRunnerFor(r.Context(), s)
	if !ready {
		notMigrated(w, "studio/run-skill（无可用模型渠道）")
		return
	}
	accountCtx := ""
	persona := ""
	if ds, ok2 := a.Store.(store.StudioDraftStore); ok2 {
		if account, _ := ds.AccountForStudio(r.Context(), s.AccountID); account != nil {
			accountCtx = a.studioAccountText(r.Context(), s, account.StyleFingerprint, 0)
			persona = llm.PersonaPromptBlock(llm.ReadPersona(account.PersonaCard))
		}
	}
	res := runner.Run(r.Context(), skillrun.Request{
		TenantID: s.TenantID, SkillID: body.SkillID, Content: content,
		Title: draft.Title, Persona: persona, Context: accountCtx, Brief: body.Brief,
	})
	if !res.OK {
		studioFail(w, res.Error)
		return
	}
	httpx.JSON(w, 200, map[string]any{"ok": true, "output": res.Output, "outputKind": res.OutputKind,
		"skillName": res.SkillName, "mocked": res.Mocked})
}

// wfStart 对位 actStartWorkflow：建运行行并同步跑编排（fake 执行器可验全链）。
func (a *App) wfStart(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireAction(w, s, "content.create") {
		return
	}
	var body struct {
		TemplateID string  `json:"templateId"`
		DraftID    *string `json:"draftId"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	ws, ok := a.wfStore(w)
	if !ok {
		return
	}
	tpl, _ := ws.TemplateVisible(r.Context(), s.TenantID, body.TemplateID, false)
	if tpl == nil {
		wfFail(w, "模板不存在")
		return
	}
	steps := workflow.ParseSteps(tpl.Steps)
	if len(steps) == 0 {
		wfFail(w, "这个模板没有步骤")
		return
	}
	executor := workflowExecutorOverride
	if executor == nil {
		executor = a.workflowExecutorFor(s)
	}
	writeStore, ok := a.Store.(store.WorkflowRunWriteStore)
	if !ok {
		notMigrated(w, "workflow run write store")
		return
	}
	if body.DraftID != nil && strings.TrimSpace(*body.DraftID) != "" {
		if ss, ok := a.Store.(store.StudioStore); ok {
			d, err := ss.DraftByAccount(r.Context(), s.AccountID, strings.TrimSpace(*body.DraftID))
			if err != nil || d == nil {
				wfFail(w, "草稿不存在或无权访问")
				return
			}
		}
	}
	runner := &workflow.Runner{Store: writeStore, Executor: executor}
	run, err := runner.Start(r.Context(), store.WorkflowRunRow{
		ID: newRunID(), WorkspaceID: s.WorkspaceID, AccountID: s.AccountID,
		TemplateID: tpl.ID, DraftID: body.DraftID,
	}, steps)
	if err != nil {
		wfFail(w, err.Error())
		return
	}
	httpx.JSON(w, 200, map[string]any{"ok": true, "runId": run.ID, "status": run.Status})
}

// workflowExecutorFor 默认按 kind 接线：skill 步走 skillrun；需外部/未迁引擎的 kind 如实报错停步。
func (a *App) workflowExecutorFor(s *store.Session) workflow.StepExecutor {
	return workflow.ExecutorFunc(func(ctx context.Context, run *store.WorkflowRunRow, step workflow.Step) (string, error) {
		switch step.Kind {
		case "skill":
			runner, ready := a.skillRunnerFor(ctx, s)
			if !ready {
				return "", errStepNoChannel
			}
			// slug → id：经 AgentData 已安装技能清单按 slug 反查（与 TS skill 步用 slug 一致）。
			skillID := step.Slug
			if ad, ok := a.Store.(store.AgentData); ok {
				if list, err := ad.ListAgentSkills(ctx, s.TenantID); err == nil {
					for _, sk := range list {
						if sk.Slug == step.Slug {
							skillID = sk.ID
						}
					}
				}
			}
			ss, _ := a.Store.(store.StudioStore)
			content := ""
			if ss != nil && run.DraftID != nil {
				_, c, found, _ := ss.LastVersion(ctx, *run.DraftID)
				if found {
					content = c
				}
			}
			res := runner.Run(ctx, skillrun.Request{TenantID: s.TenantID, SkillID: skillID, Content: content})
			if !res.OK {
				return "", errStep(res.Error)
			}
			return "技能「" + res.SkillName + "」跑完", nil
		case "notify":
			// 推送面未迁（bot 主动发送）：如实报错停步，不假装推了。
			return "", errStep("notify 步：机器人主动发送未迁（见 bot 发送面闸门）")
		default:
			return "", errStep(step.Kind + " 步引擎未迁（待该步引擎接线）")
		}
	})
}

type stepError struct{ msg string }

func (e stepError) Error() string { return e.msg }
func errStep(msg string) error    { return stepError{msg} }

var errStepNoChannel = stepError{"无可用模型渠道（skill 步需要 llm 上游层）"}
