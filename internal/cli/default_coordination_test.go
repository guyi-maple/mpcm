package cli

import (
	"bytes"
	"mpcm/internal/core"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestCurrentRepositoryIsDefaultCoordination(t *testing.T) {
	dir := t.TempDir()
	repo := filepath.Join(dir, "project")
	if err := os.Mkdir(repo, 0700); err != nil {
		t.Fatal(err)
	}
	if b, err := exec.Command("git", "init", repo).CombinedOutput(); err != nil {
		t.Fatalf("%s %v", b, err)
	}
	t.Chdir(repo)
	t.Setenv("MPCM_CONFIG", filepath.Join(dir, "state", "providers.yaml"))
	run := func(args ...string) string {
		t.Helper()
		var out, errout bytes.Buffer
		code := ExecuteWithService(args, strings.NewReader(""), &out, &errout, core.Service{})
		if code != 0 {
			t.Fatalf("%v: %s", args, errout.String())
		}
		return out.String()
	}
	run("provider", "task", "connect", "yaml", "--path", filepath.Join(dir, "tasks.yaml"))
	run("iteration", "create", "i", "--name", "Iteration")
	run("iteration", "bind", "i", "--provider-iteration", "remote")
	if got := run("provider", "coordination", "info"); !strings.Contains(got, filepath.Join(repo, ".git")) {
		t.Fatal(got)
	}
	if got := run("iteration", "binding", "i"); !strings.Contains(got, "remote") {
		t.Fatal(got)
	}
	// 未显式连接时不应悄悄把默认仓库写入配置。
	config, err := os.ReadFile(filepath.Join(dir, "state", "providers.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(config), "coordination:") {
		t.Fatalf("unexpected persistent selection: %s", config)
	}
	run("provider", "coordination", "connect", "git", "--formt-json")
	status, err := exec.Command("git", "status", "--porcelain").Output()
	if err != nil || len(status) != 0 {
		t.Fatalf("worktree changed: %q %v", status, err)
	}
}
