package api

import (
	"context"
	"sort"
	"strings"
	"time"

	"iyunci.cn/beacon/internal/store"
)

// ── listRuns 四类合并（轮12 组4）：对位 lib/runs/index.ts ──
// 五类（agent/workflow/collect/publish/browser）各取 take 条再合并，状态归一为
// running/waiting/done/failed/cancelled，waiting 优先、同状态时间倒序。
// JobRun 刻意不收（平台级定时、无 workspaceId，用户停不掉也重跑不了，同 TS）。
// 归一是纯函数：写错不报错只漏条，用例逐个钉死（见 runs_merge_test）。
// 已知与 TS 的差：Go WorkflowRunRow 无 trigger/createdAt、BrowserTask 行无
// origin/attempts/leaseUntil（退避文案与来源标签暂缺，detail 退到状态人话）。

var mergedKindLabel = map[string]string{"agent": "AI 执行", "workflow": "工作流", "collect": "采集", "publish": "发布", "browser": "浏览器任务"}

var runStatusLabel = map[string]string{"running": "进行中", "waiting": "等你处理", "done": "已完成", "failed": "失败", "cancelled": "已取消"}

var browserKindLabel = map[string]string{
	"collect_competitor": "去采一个竞对", "collect_self_profile": "去自己的主页回填数据",
	"open_and_read": "去读一个网页", "collect_self_backend": "回填创作者后台",
	"collect_competitor_recipe": "按配方采集竞对", "collect_self_recipe": "按配方回填自己的主页",
}

var publishTaskStatusLabel = map[string]string{
	"pending": "待处理", "ready": "内容已备好", "filled": "已填进后台，等你点发布",
	"submitted": "已提交到公众号草稿箱", "published": "已发布", "failed": "失败", "skipped": "已跳过",
}

func agentRunStatus(s string) string {
	switch s {
	case "awaiting_confirm", "waiting_browser":
		return "waiting"
	case "waiting_quota", "queued":
		return "running"
	case "running", "done", "failed", "cancelled":
		return s
	}
	return "running"
}

func agentRunDetail(status string, steps int, errText *string) string {
	if status == "waiting_quota" {
		return "已执行 " + itoa(steps) + " 步，今日 AI 额度用完了，北京时间 0 点重置后自动接着跑"
	}
	if status == "queued" {
		return "在排队，等前面的任务跑完就自动开始"
	}
	if errText != nil && *errText != "" {
		return *errText
	}
	if status == "waiting_browser" {
		return "已执行 " + itoa(steps) + " 步，在等你的浏览器插件把活干完"
	}
	return "已执行 " + itoa(steps) + " 步"
}

func workflowRunStatus(s string) string {
	switch s {
	case "running", "done", "failed", "cancelled":
		return s
	}
	return "running"
}

func publishRunStatus(s string) string {
	switch s {
	case "published":
		return "done"
	case "failed":
		return "failed"
	case "skipped":
		return "cancelled"
	}
	return "waiting"
}

func browserRunStatus(s string) string {
	switch s {
	case "done":
		return "done"
	case "failed":
		return "failed"
	case "expired", "cancelled":
		return "cancelled"
	case "claimed":
		return "running"
	}
	return "waiting"
}

func collectRunDetail(items, created, updated int, note *string) string {
	base := "收到 " + itoa(items) + " 条（新增 " + itoa(created) + " · 更新 " + itoa(updated) + "）"
	if note != nil && *note != "" {
		return base + " · " + *note
	}
	return base
}

type mergedRun struct {
	entry map[string]any
	at    time.Time
	rank  int
}

var runStatusRank = map[string]int{"waiting": 0, "running": 1, "failed": 2, "done": 3, "cancelled": 4}

func (a *App) mergedRuns(ctx context.Context, s *store.Session, take int) []map[string]any {
	var rows []mergedRun
	add := func(kind, id, title, status, detail, href string, at time.Time, extra map[string]any) {
		e := map[string]any{"id": id, "kind": kind, "kindLabel": mergedKindLabel[kind], "title": title,
			"status": status, "statusLabel": runStatusLabel[status], "detail": detail, "href": href, "at": at}
		for k, v := range extra {
			e[k] = v
		}
		rows = append(rows, mergedRun{entry: e, at: at, rank: runStatusRank[status]})
	}
	// AI 执行
	if rs, ok := a.Store.(store.AgentRunStore); ok {
		if runs, err := rs.ListAgentRuns(ctx, s.WorkspaceID, take); err == nil {
			for _, run := range runs {
				mine := run.MemberID == "" || run.MemberID == s.MemberID
				extra := map[string]any{"mine": mine, "memberId": run.MemberID}
				if run.WaitingOn != nil {
					extra["waitingOn"] = *run.WaitingOn
				}
				add("agent", run.ID, run.Goal, agentRunStatus(run.Status), agentRunDetail(run.Status, run.Steps, run.Error), "/assistant?run="+run.ID, run.UpdatedAt, extra)
			}
		}
	}
	// 工作流（模板名查模板表；删了给占位标题同 TS）
	if sr, ok := a.Store.(store.SmallReadStore); ok {
		tplName := map[string]string{}
		if tpls, err := sr.WfListTemplates(ctx, s.TenantID); err == nil {
			for _, t := range tpls {
				tplName[t.ID] = strings.TrimSpace(t.Emoji + " " + t.Name)
			}
		}
		if runs, err := sr.WfListRuns(ctx, s.WorkspaceID, take); err == nil {
			for _, run := range runs {
				title := tplName[run.TemplateID]
				if title == "" {
					title = "（这个智能体已经被删了）"
				}
				detail := "跑到第 " + itoa(run.StepIndex+1) + " 步"
				if run.Error != nil && *run.Error != "" {
					detail = *run.Error
				}
				add("workflow", run.ID, title, workflowRunStatus(run.Status), detail, "/runs", run.UpdatedAt, nil)
			}
		}
	}
	// 采集（已完成批次台账，一律 done）
	if ms, ok := a.Store.(store.RunsMergeStore); ok {
		if runs, err := ms.CollectionRunsAll(ctx, s.WorkspaceID, take); err == nil {
			for _, run := range runs {
				href := "/data"
				if run.Scope == "rival" {
					href = "/competitors"
				}
				add("collect", "", platformNameOf(run.Platform)+" · "+run.TargetName, "done", collectRunDetail(run.Items, run.Created, run.Updated, run.Note), href, run.RanAt, nil)
			}
		}
	}
	// 发布（计划下任务平铺；workspaceId 在计划上，不按账号过滤同 TS）
	if pr, ok := a.Store.(store.PublishReadStore); ok {
		if plans, err := pr.PublishPlansFull(ctx, s.WorkspaceID, "", "", "", take); err == nil {
			for _, plan := range plans {
				for _, t := range plan.Tasks {
					detail := publishTaskStatusLabel[t.Status]
					if t.Error != nil && *t.Error != "" {
						detail = *t.Error
					}
					if detail == "" {
						detail = t.Status
					}
					add("publish", t.ID, t.Title+" → "+platformNameOf(t.Platform), publishRunStatus(t.Status), detail, "/publish", plan.CreatedAt, nil)
				}
			}
		}
	}
	// 浏览器任务
	if ad, ok := a.Store.(store.AgentData); ok {
		if tasks, err := ad.ListAgentBrowserTasks(ctx, s.WorkspaceID, take); err == nil {
			for _, t := range tasks {
				title := browserKindLabel[t.Kind]
				if title == "" {
					title = t.Kind
				}
				detail := ""
				if t.Status == "pending" {
					detail = "等你的浏览器打开插件"
				}
				if t.Result != nil && *t.Result != "" {
					detail = *t.Result
				} else if t.Error != nil && *t.Error != "" {
					detail = *t.Error
				}
				add("browser", t.ID, title, browserRunStatus(t.Status), detail, "/runs", t.CreatedAt, nil)
			}
		}
	}
	sort.SliceStable(rows, func(i, j int) bool {
		if rows[i].rank != rows[j].rank {
			return rows[i].rank < rows[j].rank
		}
		return rows[i].at.After(rows[j].at)
	})
	out := []map[string]any{}
	for _, r := range rows {
		out = append(out, r.entry)
	}
	return out
}

func countRunsByStatus(rows []map[string]any) map[string]int {
	out := map[string]int{"running": 0, "waiting": 0, "done": 0, "failed": 0, "cancelled": 0}
	for _, r := range rows {
		if st, ok := r["status"].(string); ok {
			out[st]++
		}
	}
	return out
}
