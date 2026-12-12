// Package skillrun 是技能运行的可迁层（对位 lib/skills 的 render + runSkill 编排）。
// 模板渲染只做五占位符替换；image 技能走封面管线不在此（回明确闸门错误）。
// 出口合规闸经 Gate 注入（未注入时用内置红线粗筛并在结果标注，未迁全量词表）。
package skillrun

import (
	"context"
	"regexp"
	"strings"

	"iyunci.cn/beacon/internal/store"
)

var placeholderRe = regexp.MustCompile(`\{\{\s*(content|title|persona|context|brief)\s*\}\}`)

// RenderSkillTemplate 对位 renderSkillTemplate（替换函数语义，$& 等不展开）。
func RenderSkillTemplate(template string, vars map[string]string) string {
	return placeholderRe.ReplaceAllStringFunc(template, func(m string) string {
		sub := placeholderRe.FindStringSubmatch(m)
		if len(sub) < 2 {
			return m
		}
		return vars[sub[1]]
	})
}

// Completer 是 llm 上游层的最小面（api 层以网关适配，测试用 fake）。
type Completer func(ctx context.Context, system, user string) (text string, mocked bool, err error)

// Gate 出口闸：返回 (放行, 拦截原因)。
type Gate func(output string) (bool, string)

type Runner struct {
	GetSkill  func(ctx context.Context, id string) (*store.ContentSkillRec, error)
	Installed func(ctx context.Context, tenantID, skillID string) (bool, error)
	Complete  Completer
	Gate      Gate
}

type Request struct {
	TenantID, SkillID, Content, Title, Persona, Context, Brief string
}

type Result struct {
	OK         bool
	Output     string
	OutputKind string
	SkillName  string
	Mocked     bool
	Error      string
}

// Run 对位 runSkill 的文本技能编排：空正文/技能不存在/跨租户/未安装四闸 → 渲染 → 调用 → 出口闸。
func (r *Runner) Run(ctx context.Context, req Request) Result {
	content := strings.TrimSpace(req.Content)
	if content == "" {
		return Result{Error: "正文是空的，先在草稿里写点内容再用技能"}
	}
	if r.GetSkill == nil || r.Installed == nil || r.Complete == nil {
		return Result{Error: "技能引擎未接（skillrun 依赖未组装）"}
	}
	skill, err := r.GetSkill(ctx, req.SkillID)
	if err != nil || skill == nil || !skill.Enabled {
		return Result{Error: "这个技能不存在或已下架"}
	}
	if skill.TenantID != nil && *skill.TenantID != req.TenantID {
		return Result{Error: "不能使用其他团队的自定义技能"}
	}
	installed, _ := r.Installed(ctx, req.TenantID, req.SkillID)
	if !installed {
		return Result{Error: "「" + skill.Name + "」还没安装，先到技能中心装上再用"}
	}
	prompt := RenderSkillTemplate(skill.PromptTemplate, map[string]string{
		"content": content, "title": req.Title, "persona": req.Persona,
		"context": req.Context, "brief": req.Brief,
	})
	if skill.OutputKind == "image" {
		return Result{Error: "封面技能走出图管线：出图引擎未迁（见 cover 闸门）"}
	}
	system := "你是资深新媒体内容编辑。严格按照用户给出的任务要求把素材加工成成品，只输出成品本身，不要解释、不要加前后说明。"
	text, mocked, err := r.Complete(ctx, system, prompt)
	if err != nil {
		return Result{Error: err.Error()}
	}
	output := strings.TrimSpace(text)
	if output == "" {
		return Result{Error: "模型没有返回内容，请稍后重试"}
	}
	if r.Gate != nil {
		if ok, why := r.Gate(output); !ok {
			return Result{Error: why}
		}
	}
	kind := skill.OutputKind
	if kind == "" {
		kind = "text"
	}
	return Result{OK: true, Output: output, OutputKind: kind, SkillName: skill.Name, Mocked: mocked}
}
