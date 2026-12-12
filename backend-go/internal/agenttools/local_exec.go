package agenttools

// 本机执行类工具（批3）：默认关闭，必须显式配置才启用。
// 安全边界：工作目录白名单（防路径穿越）、命令白名单（不用 shell、禁元字符拼串）、
// 超时、输出截断、审计日志（Audit 回调，只记命令名/参数个数/结果，不记文件内容）。

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

type LocalExecutor struct {
	Enabled  bool
	WorkDir  string
	Commands map[string]bool // 允许的可执行文件名（如 git、go、ls）
	Timeout  time.Duration
	Audit    func(event string, fields map[string]any)
	// Browser 浏览器驱动钩子（browse_local/operate_browser/record_ai_citation 用；nil=未组装）。
	Browser func(ctx context.Context, action, url, instruction string) (string, error)
}

func (l *LocalExecutor) audit(event string, fields map[string]any) {
	if l != nil && l.Audit != nil {
		l.Audit(event, fields)
	}
}

func (l *LocalExecutor) ready() (string, bool) {
	if l == nil || !l.Enabled {
		return "本机执行未开启：需显式配置 BEACON_LOCAL_EXEC_ENABLED=1 与 BEACON_LOCAL_EXEC_WORKDIR（默认关闭）", false
	}
	if strings.TrimSpace(l.WorkDir) == "" {
		return "本机执行未配置工作目录：需 BEACON_LOCAL_EXEC_WORKDIR", false
	}
	return "", true
}

// LocalFromEnv 从 env 组装（默认关闭）。commands 为逗号分隔的可执行文件名白名单。
func LocalFromEnv() *LocalExecutor {
	enabled := os.Getenv("BEACON_LOCAL_EXEC_ENABLED") == "1"
	cmds := map[string]bool{}
	for _, c := range strings.Split(os.Getenv("BEACON_LOCAL_EXEC_COMMANDS"), ",") {
		if c = strings.TrimSpace(c); c != "" {
			cmds[c] = true
		}
	}
	return &LocalExecutor{Enabled: enabled, WorkDir: os.Getenv("BEACON_LOCAL_EXEC_WORKDIR"), Commands: cmds, Timeout: 15 * time.Second}
}

func (l *LocalExecutor) resolve(path string) (string, error) {
	if path == "" {
		return l.WorkDir, nil
	}
	clean := filepath.Clean(path)
	if filepath.IsAbs(clean) {
		rel, err := filepath.Rel(l.WorkDir, clean)
		if err != nil || strings.HasPrefix(rel, "..") {
			return "", fmt.Errorf("路径越出工作目录白名单")
		}
		return clean, nil
	}
	joined := filepath.Join(l.WorkDir, clean)
	rel, err := filepath.Rel(l.WorkDir, joined)
	if err != nil || strings.HasPrefix(rel, "..") {
		return "", fmt.Errorf("路径越出工作目录白名单")
	}
	return joined, nil
}

const maxLocalOutput = 8000

func truncOut(s string) string {
	r := []rune(s)
	if len(r) > maxLocalOutput {
		return string(r[:maxLocalOutput]) + "\n[输出已截断]"
	}
	return s
}

// RunShell 不经 shell：首 token 必须在白名单内，参数逐个传 exec，禁管道/重定向等元字符参数。
func (l *LocalExecutor) RunShell(ctx context.Context, command string) (string, error) {
	if gate, ok := l.ready(); !ok {
		return "", fmt.Errorf("%s", gate)
	}
	fields := strings.Fields(command)
	if len(fields) == 0 {
		return "", fmt.Errorf("命令为空")
	}
	base := filepath.Base(fields[0])
	if !l.Commands[base] {
		return "", fmt.Errorf("命令 %s 不在本机命令白名单（BEACON_LOCAL_EXEC_COMMANDS）内", base)
	}
	for _, a := range fields[1:] {
		if strings.ContainsAny(a, "|&;<>`$") || strings.Contains(a, "$(") {
			return "", fmt.Errorf("参数含 shell 元字符，已拒绝（本机执行不经 shell）")
		}
	}
	timeout := l.Timeout
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	cctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(cctx, base, fields[1:]...)
	cmd.Dir = l.WorkDir
	out, err := cmd.CombinedOutput()
	l.audit("run_shell", map[string]any{"cmd": base, "argc": len(fields) - 1, "ok": err == nil})
	if err != nil {
		return "", fmt.Errorf("命令执行失败：%v，输出：%s", err, truncOut(string(out)))
	}
	return truncOut(string(out)), nil
}

func (l *LocalExecutor) ReadFile(_ context.Context, path string) (string, error) {
	if gate, ok := l.ready(); !ok {
		return "", fmt.Errorf("%s", gate)
	}
	full, err := l.resolve(path)
	if err != nil {
		return "", err
	}
	b, err := os.ReadFile(full)
	if err != nil {
		return "", err
	}
	l.audit("read_file", map[string]any{"path": path, "bytes": len(b)})
	return truncOut(string(b)), nil
}

func (l *LocalExecutor) WriteFile(_ context.Context, path, content string) (string, error) {
	if gate, ok := l.ready(); !ok {
		return "", fmt.Errorf("%s", gate)
	}
	full, err := l.resolve(path)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		return "", err
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		return "", err
	}
	l.audit("write_file", map[string]any{"path": path, "bytes": len(content)})
	return fmt.Sprintf("已写入 %s（%d 字节）", path, len(content)), nil
}

func (l *LocalExecutor) ListDir(_ context.Context, path string) (string, error) {
	if gate, ok := l.ready(); !ok {
		return "", fmt.Errorf("%s", gate)
	}
	full, err := l.resolve(path)
	if err != nil {
		return "", err
	}
	ents, err := os.ReadDir(full)
	if err != nil {
		return "", err
	}
	var names []string
	for _, e := range ents {
		names = append(names, e.Name())
	}
	sort.Strings(names)
	l.audit("list_dir", map[string]any{"path": path, "count": len(names)})
	return truncOut(strings.Join(names, "\n")), nil
}

func (l *LocalExecutor) Browse(ctx context.Context, action, url, instruction string) (string, error) {
	if gate, ok := l.ready(); !ok {
		return "", fmt.Errorf("%s", gate)
	}
	if l.Browser == nil {
		return "", fmt.Errorf("本机浏览器驱动未组装：需 publisher/connector 浏览器驱动在线（批5联调）")
	}
	out, err := l.Browser(ctx, action, url, instruction)
	l.audit("browser", map[string]any{"action": action, "ok": err == nil})
	return truncOut(out), err
}
