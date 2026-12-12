package agent

// 产物登记（对位 lib/agent/artifacts.ts）：工具结果 JSON 里的 artifacts 在这一个咽喉统一解析登记；
// 记不下来只是清单少一条，绝不影响执行本身（旁路增强，吞错）。种类落点未登记的不编地址。

import (
	"context"
	"encoding/json"

	"iyunci.cn/beacon/internal/store"
)

// Artifact 一件产物（与 agenttools.Artifact 同形状，避免反向依赖在 agent 层重声明解析）。
type Artifact struct {
	Kind  string `json:"kind"`
	RefID string `json:"refId"`
	Label string `json:"label"`
}

var artifactHrefs = map[string]func(string) string{
	"draft":         func(id string) string { return "/studio?draft=" + id },
	"draft_version": func(id string) string { return "/studio?draft=" + id },
	"topic":         func(string) string { return "/topics" },
	"image":         func(string) string { return "/images" },
	"publish_plan":  func(id string) string { return "/publish?plan=" + id },
	"schedule":      func(string) string { return "/workflows#schedules" },
	"browser_task":  func(string) string { return "/runs" },
}

var artifactLabels = map[string]string{
	"draft": "草稿", "draft_version": "新版本", "topic": "选题", "image": "图片",
	"publish_plan": "发布计划", "schedule": "定时计划", "browser_task": "浏览器任务",
}

// ArtifactHref 没登记过的种类回空（指到猜的页面比不给链接更糟）。
func ArtifactHref(kind, refID string) string {
	if f, ok := artifactHrefs[kind]; ok {
		return f(refID)
	}
	return ""
}

func ArtifactKindLabel(kind string) string {
	if l, ok := artifactLabels[kind]; ok {
		return l
	}
	return kind
}

// ParseArtifacts 从工具回灌 JSON 里解析 artifacts（解析不了回空，不报错）。
func ParseArtifacts(resultJSON string) []Artifact {
	var body struct {
		Artifacts []Artifact `json:"artifacts"`
	}
	if json.Unmarshal([]byte(resultJSON), &body) != nil {
		return nil
	}
	out := []Artifact{}
	for _, a := range body.Artifacts {
		if a.Kind == "" || a.RefID == "" {
			continue
		}
		if len([]rune(a.Label)) > 200 {
			a.Label = string([]rune(a.Label)[:200])
		}
		out = append(out, a)
	}
	return out
}

// RecordArtifacts 旁路登记：失败吞掉（清单少一条不能拖垮执行）。
func RecordArtifacts(ctx context.Context, st store.AgentArtifactStore, runID string, items []Artifact) {
	if st == nil || len(items) == 0 {
		return
	}
	rows := make([]store.AgentArtifactRow, 0, len(items))
	for _, a := range items {
		rows = append(rows, store.AgentArtifactRow{RunID: runID, Kind: a.Kind, RefID: a.RefID, Label: a.Label})
	}
	_ = st.CreateAgentArtifacts(ctx, rows)
}

// ArtifactHook 组 Runner.Artifacts 用的标准实现：解析结果 JSON 并登记。
func ArtifactHook(st store.AgentArtifactStore) func(ctx context.Context, rec store.AgentRunRecord, call PendingCall, result string) {
	return func(ctx context.Context, rec store.AgentRunRecord, _ PendingCall, result string) {
		RecordArtifacts(ctx, st, rec.ID, ParseArtifacts(result))
	}
}
