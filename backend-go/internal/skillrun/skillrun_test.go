package skillrun

import (
	"context"
	"strings"
	"testing"

	"iyunci.cn/beacon/internal/store"
)

func TestRenderAndRun(t *testing.T) {
	if got := RenderSkillTemplate("把{{content}}改成{{ title }}风 {{unknown}}", map[string]string{"content": "正文$&", "title": "口语"}); got != "把正文$&改成口语风 {{unknown}}" {
		t.Fatalf("渲染不对: %s", got)
	}
	skill := &store.ContentSkillRec{ID: "sk1", Name: "改写", Enabled: true, PromptTemplate: "改：{{content}}", OutputKind: "markdown"}
	r := &Runner{
		GetSkill:  func(context.Context, string) (*store.ContentSkillRec, error) { return skill, nil },
		Installed: func(context.Context, string, string) (bool, error) { return true, nil },
		Complete: func(_ context.Context, _, user string) (string, bool, error) {
			if !strings.Contains(user, "改：你好") {
				t.Fatalf("prompt 不对: %s", user)
			}
			return " 改好的 ", true, nil
		},
	}
	res := r.Run(context.Background(), Request{TenantID: "t1", SkillID: "sk1", Content: "你好"})
	if !res.OK || res.Output != "改好的" || !res.Mocked {
		t.Fatalf("运行不对: %+v", res)
	}
	// 未安装闸
	r.Installed = func(context.Context, string, string) (bool, error) { return false, nil }
	if res := r.Run(context.Background(), Request{TenantID: "t1", SkillID: "sk1", Content: "x"}); res.OK || !strings.Contains(res.Error, "还没安装") {
		t.Fatalf("未安装闸不对: %+v", res)
	}
	// image 技能闸门
	skill.OutputKind = "image"
	r.Installed = func(context.Context, string, string) (bool, error) { return true, nil }
	if res := r.Run(context.Background(), Request{TenantID: "t1", SkillID: "sk1", Content: "x"}); res.OK || !strings.Contains(res.Error, "出图引擎未迁") {
		t.Fatalf("image 闸门不对: %+v", res)
	}
}
