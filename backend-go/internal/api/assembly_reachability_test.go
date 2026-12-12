package api

import (
	"net/http/httptest"
	"testing"
)

// 生产组装可达性：内存 store（与 PG 同接口面）下各 *Store helper 必须 ok=true，
// 证明 handler 不会误触发 notMigrated 防御回退；真未组装的回退本身保留。
func TestStoreHelpersReachableWithMemory(t *testing.T) {
	app, _ := testApp(t)
	checks := map[string]func() bool{
		"agentRunStore": func() bool { _, ok := app.agentRunStore(httptest.NewRecorder()); return ok },
		"apiTokenStore": func() bool { _, ok := app.apiTokenStore(httptest.NewRecorder()); return ok },
		"payWriteStore": func() bool { _, ok := app.payWriteStore(httptest.NewRecorder()); return ok },
		"extStore":      func() bool { _, ok := app.extStore(httptest.NewRecorder()); return ok },
		"memberStore":   func() bool { _, ok := app.memberStore(httptest.NewRecorder()); return ok },
		"settingsStore": func() bool { _, ok := app.settingsStore(httptest.NewRecorder()); return ok },
		"skillsStore":   func() bool { _, ok := app.skillsStore(httptest.NewRecorder()); return ok },
		"studioStore":   func() bool { _, ok := app.studioStore(httptest.NewRecorder()); return ok },
		"webAppStore":   func() bool { _, ok := app.webAppStore(httptest.NewRecorder()); return ok },
		"wfStore":       func() bool { _, ok := app.wfStore(httptest.NewRecorder()); return ok },
	}
	for name, fn := range checks {
		if !fn() {
			t.Errorf("%s 在内存组装下应可达（不应触发防御回退）", name)
		}
	}
}
