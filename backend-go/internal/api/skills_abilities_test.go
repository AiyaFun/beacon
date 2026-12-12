package api

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestSkillsAbilitiesEndpoint(t *testing.T) {
	a, mem := testApp(t)
	h := webSession(mem, "owner")
	rec := do(a, "GET", "/api/app/skills/abilities", h, "")
	if rec.Code != 200 {
		t.Fatalf("abilities GET: %d %s", rec.Code, rec.Body.String())
	}
	var body struct {
		OK    bool `json:"ok"`
		Tools []struct {
			Name    string `json:"name"`
			Label   string `json:"label"`
			Enabled bool   `json:"enabled"`
		} `json:"tools"`
		CanManage   bool `json:"canManage"`
		BrowserRead struct {
			Enabled   bool     `json:"enabled"`
			Allowlist []string `json:"allowlist"`
		} `json:"browserRead"`
		Registry []struct {
			ID   string `json:"id"`
			Type string `json:"type"`
		} `json:"registry"`
		Summary struct {
			Total int `json:"total"`
		} `json:"summary"`
	}
	if err := json.Unmarshal([]byte(rec.Body.String()), &body); err != nil {
		t.Fatalf("abilities JSON: %v", err)
	}
	if !body.OK || len(body.Tools) == 0 {
		t.Fatalf("tools empty: %s", rec.Body.String())
	}
	names := map[string]bool{}
	for _, tl := range body.Tools {
		names[tl.Name] = true
		if tl.Label == "" {
			t.Fatalf("tool %s label empty", tl.Name)
		}
	}
	for _, want := range []string{"run_skill", "create_draft", "list_hot"} {
		if !names[want] {
			t.Fatalf("tool %s missing", want)
		}
	}
	if !body.CanManage {
		t.Fatal("owner should canManage byok")
	}
	if len(body.BrowserRead.Allowlist) != 15 {
		t.Fatalf("allowlist %d", len(body.BrowserRead.Allowlist))
	}
	types := map[string]bool{}
	for _, row := range body.Registry {
		types[row.Type] = true
	}
	for _, want := range []string{"tool", "executor", "model"} {
		if !types[want] {
			t.Fatalf("registry type %s missing", want)
		}
	}
	if body.Summary.Total != len(body.Registry) {
		t.Fatalf("summary total %d != registry %d", body.Summary.Total, len(body.Registry))
	}
	// 未登录 401
	rec2 := do(a, "GET", "/api/app/skills/abilities", nil, "")
	if rec2.Code != 401 {
		t.Fatalf("unauth should 401: %d", rec2.Code)
	}
	if !strings.Contains(rec.Body.String(), "executor:browser") {
		t.Fatal("executor row missing")
	}
}
