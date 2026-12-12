package workflow

import (
	"context"
	"errors"
	"strings"
	"testing"

	"iyunci.cn/beacon/internal/store"
)

func TestStepsAndRunner(t *testing.T) {
	steps := ParseSteps(`[{"kind":"topic","count":99},{"kind":"skill","slug":"xhs"},{"kind":"bogus"},{"kind":"publish","platforms":["douyin"]}]`)
	if len(steps) != 3 || steps[0].Count != 6 {
		t.Fatalf("解析不对: %+v", steps)
	}
	if StepLabel(steps[1]) != "跑技能：xhs" || !CostsMoney(steps[1]) || CostsMoney(steps[2]) {
		t.Fatal("label/costs 不对")
	}
	if got := ParseSteps("not json"); len(got) != 0 {
		t.Fatal("坏模板应为空")
	}
	mem := store.NewMemory()
	r := &Runner{Store: mem, Executor: ExecutorFunc(func(_ context.Context, _ *store.WorkflowRunRow, s Step) (string, error) {
		if s.Kind == "skill" {
			return "", errors.New("技能引擎未接")
		}
		return "ok", nil
	})}
	run, err := r.Start(context.Background(), store.WorkflowRunRow{ID: "wr1", WorkspaceID: "ws1"}, steps)
	if err != nil {
		t.Fatal(err)
	}
	if run.Status != "failed" || run.StepIndex != 1 || !strings.Contains(run.Log, "技能引擎未接") {
		t.Fatalf("一步失败就停不对: %+v", run)
	}
	// 全成
	r.Executor = ExecutorFunc(func(context.Context, *store.WorkflowRunRow, Step) (string, error) { return "", nil })
	run, _ = r.Start(context.Background(), store.WorkflowRunRow{ID: "wr2", WorkspaceID: "ws1"}, steps)
	if run.Status != "done" || run.StepIndex != 3 {
		t.Fatalf("全成不对: %+v", run)
	}
}
