package workflow

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"iyunci.cn/beacon/internal/store"
)

// StepExecutor 执行一步。kind 未接时回 error，本层如实停步并记日志。
// Publish 步只许建计划：Executor 收到 Step.Kind=="publish" 时必须只建计划不真发。
type StepExecutor interface {
	Execute(ctx context.Context, run *store.WorkflowRunRow, step Step) (message string, err error)
}

// ExecutorFunc 适配函数。
type ExecutorFunc func(ctx context.Context, run *store.WorkflowRunRow, step Step) (string, error)

func (f ExecutorFunc) Execute(ctx context.Context, run *store.WorkflowRunRow, step Step) (string, error) {
	return f(ctx, run, step)
}

// Runner 编排：建运行行 → 逐步执行（每步落 log+stepIndex）→ 终态落库。
type Runner struct {
	Store    store.WorkflowRunWriteStore
	Executor StepExecutor
	Now      func() time.Time
}

func (r *Runner) now() time.Time {
	if r.Now != nil {
		return r.Now()
	}
	return time.Now()
}

type StepLog struct {
	Kind    string `json:"kind"`
	Label   string `json:"label"`
	OK      bool   `json:"ok"`
	Message string `json:"message"`
	At      string `json:"at"`
}

// Start 建一条运行并同步跑完（调用方决定同步/异步；kick 语义在 api 层以 goroutine 承担）。
func (r *Runner) Start(ctx context.Context, run store.WorkflowRunRow, steps []Step) (*store.WorkflowRunRow, error) {
	if r.Store == nil || r.Executor == nil {
		return nil, fmt.Errorf("workflow runner 未组装（store/executor 未接）")
	}
	if len(steps) == 0 {
		return nil, fmt.Errorf("这个模板没有步骤")
	}
	if run.Status == "" {
		run.Status = "running"
	}
	run.Log = "[]"
	if err := r.Store.CreateWorkflowRun(ctx, run); err != nil {
		return nil, err
	}
	logs := []StepLog{}
	fail := func(i int, msg string) (*store.WorkflowRunRow, error) {
		b, _ := json.Marshal(logs)
		run.Log = string(b)
		run.StepIndex = i
		run.Status = "failed"
		run.Error = &msg
		_ = r.Store.UpdateWorkflowRun(ctx, run)
		return &run, nil
	}
	for i, step := range steps {
		msg, err := r.Executor.Execute(ctx, &run, step)
		at := r.now().Format(time.RFC3339)
		if err != nil {
			logs = append(logs, StepLog{Kind: step.Kind, Label: StepLabel(step), OK: false, Message: err.Error(), At: at})
			return fail(i, fmt.Sprintf("第 %d 步（%s）没跑成：%s", i+1, StepLabel(step), err.Error()))
		}
		if msg == "" {
			msg = "完成"
		}
		logs = append(logs, StepLog{Kind: step.Kind, Label: StepLabel(step), OK: true, Message: msg, At: at})
		b, _ := json.Marshal(logs)
		run.Log = string(b)
		run.StepIndex = i + 1
		_ = r.Store.UpdateWorkflowRun(ctx, run)
	}
	run.Status = "done"
	run.Error = nil
	_ = r.Store.UpdateWorkflowRun(ctx, run)
	if strings.TrimSpace(run.Log) == "" {
		run.Log = "[]"
	}
	return &run, nil
}
