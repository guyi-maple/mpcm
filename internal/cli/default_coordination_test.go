package cli

import (
	"bytes"
	"encoding/json"
	"mpcm/internal/core"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestDefaultProviders(t *testing.T) {
	dir := t.TempDir()
	repo := filepath.Join(dir, "project")
	if err := os.Mkdir(repo, 0700); err != nil {
		t.Fatal(err)
	}
	if b, err := exec.Command("git", "init", repo).CombinedOutput(); err != nil {
		t.Fatalf("%s %v", b, err)
	}
	t.Chdir(repo)
	configPath := filepath.Join("..", "state", "providers.yaml")
	dataDir := filepath.Join(repo, ".mpcm")
	taskPath := filepath.Join(dataDir, "tasks.yaml")
	t.Setenv("MPCM_CONFIG", configPath)
	run := func(args ...string) string {
		t.Helper()
		var out, errout bytes.Buffer
		code := ExecuteWithService(args, strings.NewReader(""), &out, &errout, core.Service{})
		if code != 0 {
			t.Fatalf("%v: %s", args, errout.String())
		}
		return out.String()
	}
	if got := run("provider", "task", "info"); !strings.Contains(got, taskPath) {
		t.Fatal(got)
	}
	if got := run("provider", "storage", "info"); !strings.Contains(got, ".mpcm-local") {
		t.Fatal(got)
	}
	if got := run("provider", "storage", "--help"); !strings.Contains(got, ".mpcm-local") {
		t.Fatal(got)
	}
	var info map[string]string
	if err := json.Unmarshal([]byte(run("provider", "task", "info", "--formt-json")), &info); err != nil || info["path"] != taskPath {
		t.Fatalf("unexpected default task info: %v, %v", info, err)
	}
	if err := json.Unmarshal([]byte(run("provider", "storage", "info", "--formt-json")), &info); err != nil || info["path"] != ".mpcm-local" {
		t.Fatalf("unexpected default storage info: %v, %v", info, err)
	}
	if got := run("provider", "task", "check"); !strings.Contains(got, "provider: yaml") {
		t.Fatal(got)
	}
	if _, err := os.Stat(configPath); !os.IsNotExist(err) {
		t.Fatalf("default selection was persisted: %v", err)
	}
	if _, err := os.Stat(taskPath); !os.IsNotExist(err) {
		t.Fatalf("task file created before the first task: %v", err)
	}
	run("iteration", "create", "i", "--name", "Iteration")
	run("iteration", "current", "i")
	run("task", "create", "--title", "Default YAML task")
	for _, name := range []string{"iterations.yaml", "iteration-tasks.yaml"} {
		if _, err := os.Stat(filepath.Join(repo, ".mpcm-local", name)); err != nil {
			t.Fatalf("missing project data %s: %v", name, err)
		}
		if _, err := os.Stat(filepath.Join(filepath.Dir(configPath), name)); !os.IsNotExist(err) {
			t.Fatalf("unexpected data beside config %s: %v", name, err)
		}
	}
	if got := run("task", "list"); !strings.Contains(got, "Default YAML task") {
		t.Fatal(got)
	}
	if _, err := os.Stat(taskPath); err != nil {
		t.Fatalf("missing default task file: %v", err)
	}
	run("iteration", "bind", "i", "--provider-iteration", "remote")
	if got := run("provider", "coordination", "info"); !strings.Contains(got, filepath.Join(repo, ".git")) {
		t.Fatal(got)
	}
	if got := run("iteration", "binding", "i"); !strings.Contains(got, "remote") {
		t.Fatal(got)
	}
	// 默认项由运行时解析，切换迭代时无需将它们固化到配置。
	config, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(config), "coordination:") || strings.Contains(string(config), "task:") {
		t.Fatalf("unexpected persistent selection: %s", config)
	}
	// 移动配置文件后，原有迭代和任务仍从项目数据目录读取。
	newConfigPath := filepath.Join(dir, "moved-config.yaml")
	if err := os.Rename(configPath, newConfigPath); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MPCM_CONFIG", newConfigPath)
	if got := run("task", "list"); !strings.Contains(got, "Default YAML task") {
		t.Fatal(got)
	}
	// 显式连接同一文件时，任务仍属于原来的迭代。
	run("provider", "task", "connect", "yaml", "--path", taskPath)
	if got := run("task", "list"); !strings.Contains(got, "Default YAML task") {
		t.Fatal(got)
	}
	run("provider", "coordination", "connect", "git", "--formt-json")
	status, err := exec.Command("git", "status", "--porcelain", "--", ".", ":(exclude).mpcm", ":(exclude).mpcm-local").Output()
	if err != nil || len(status) != 0 {
		t.Fatalf("unexpected worktree status: %q %v", status, err)
	}
}
