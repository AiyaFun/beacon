// Package workflow 是工作流运行的可迁层（对位 lib/workflow/steps.ts + run.ts 编排）。
// 三条规矩与 TS 一致：一步失败就停；publish 步只建计划绝不真发（由 Executor 契约保证，
// 本层对 publish 步强制走 PlanOnly 标记）；每步走各自已有的闸，本层不新开绕过通道。
// 具体步骤引擎（LLM/出图/采集）经 Executor 注入，未接的 kind 回明确错误并如实停步。
package workflow

import (
	"encoding/json"
	"strings"
)

// Step 一步（字段按 kind 取用，未知字段忽略、坏值按缺省）。
type Step struct {
	Kind           string   `json:"kind"`
	Count          int      `json:"count,omitempty"`
	Platform       string   `json:"platform,omitempty"`
	TopicID        string   `json:"topicId,omitempty"`
	Slug           string   `json:"slug,omitempty"`
	StyleKey       string   `json:"styleKey,omitempty"`
	SpecKey        string   `json:"specKey,omitempty"`
	Platforms      []string `json:"platforms,omitempty"`
	Target         string   `json:"target,omitempty"`
	Bot            string   `json:"bot,omitempty"`
	Goal           string   `json:"goal,omitempty"`
	Deliverable    string   `json:"deliverable,omitempty"`
	MaxCalls       int      `json:"maxCalls,omitempty"`
	TimeoutMinutes int      `json:"timeoutMinutes,omitempty"`
	Title          string   `json:"title,omitempty"`
}

var kindLabels = map[string]string{
	"topic": "生成选题推荐", "draft": "生成初稿", "skill": "跑技能", "gate_compliance": "合规红线门禁",
	"cover": "生成封面", "illustration": "生成配图", "publish": "建发布计划", "analyze": "写简报",
	"handoff": "接力一跳", "notify": "推送通知",
}

var analyzeLabels = map[string]string{
	"performance": "最近作品表现", "rivals": "竞对近况", "readers": "读者提问",
}

// ParseSteps 对位 parseSteps：坏模板解析不了当空（界面显示无步骤），不打挂整页。
func ParseSteps(raw string) []Step {
	var steps []Step
	if json.Unmarshal([]byte(raw), &steps) != nil {
		return []Step{}
	}
	out := []Step{}
	for _, s := range steps {
		if _, ok := kindLabels[s.Kind]; !ok {
			continue
		}
		if s.Kind == "topic" && (s.Count < 1 || s.Count > 12) {
			s.Count = 6
		}
		if s.Kind == "illustration" && (s.Count < 1 || s.Count > 6) {
			s.Count = 3
		}
		if s.Kind == "handoff" {
			if s.Deliverable == "" {
				s.Deliverable = "answer"
			}
			if s.TimeoutMinutes < 1 || s.TimeoutMinutes > 60 {
				s.TimeoutMinutes = 20
			}
		}
		out = append(out, s)
		if len(out) >= 10 {
			break
		}
	}
	return out
}

// StepLabel 对位 stepLabel。
func StepLabel(s Step) string {
	base := kindLabels[s.Kind]
	switch s.Kind {
	case "skill":
		return base + "：" + s.Slug
	case "topic":
		return base + "（" + itoa(s.Count) + " 条）"
	case "illustration":
		return base + "（" + itoa(s.Count) + " 张）"
	case "publish":
		return base + "（" + strings.Join(s.Platforms, "、") + "）"
	case "analyze":
		return base + "：" + analyzeLabels[s.Target]
	case "handoff":
		return base + "：" + s.Bot
	}
	return base
}

// CostsMoney 对位 costsMoney：publish/notify 不花模型钱，其余都可能。
func CostsMoney(s Step) bool {
	return s.Kind != "publish" && s.Kind != "notify"
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	s := ""
	for n > 0 {
		s = string(rune('0'+n%10)) + s
		n /= 10
	}
	return s
}
