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

func TestBindExplainsMissingCoordinationAndSucceedsAfterConnect(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	config := filepath.Join(dir, "providers.yaml")
	t.Setenv("MPCM_CONFIG", config)
	data := "task:\n  name: ones\n  settings:\n    url: https://example.invalid/mcp\n    project: p\n    issue_type: t\n    token_file: /tmp/token\n"
	if err := os.WriteFile(config, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	run := func(want int, args ...string) string {
		t.Helper()
		var out, errout bytes.Buffer
		code := ExecuteWithService(args, strings.NewReader(""), &out, &errout, core.Service{})
		if code != want {
			t.Fatalf("%v: code=%d stdout=%s stderr=%s", args, code, out.String(), errout.String())
		}
		return out.String() + errout.String()
	}
	run(0, "iteration", "create", "sprint-1", "--name", "Sprint")
	msg := run(1, "iteration", "bind", "sprint-1", "--provider-iteration", "remote")
	if !strings.Contains(msg, "coordination provider") || !strings.Contains(msg, "provider coordination connect git --path") {
		t.Fatal(msg)
	}
	if _, err := os.Stat(filepath.Join(dir, ".mpcm", "iteration-bindings.yaml")); !os.IsNotExist(err) {
		t.Fatalf("unexpected binding write: %v", err)
	}
	repo := filepath.Join(dir, "coord.git")
	if output, err := exec.Command("git", "init", "--bare", repo).CombinedOutput(); err != nil {
		t.Fatalf("%s %v", output, err)
	}
	run(0, "provider", "coordination", "connect", "git", "--path", repo)
	run(0, "iteration", "bind", "sprint-1", "--provider-iteration", "remote")
	if got := run(0, "iteration", "binding", "sprint-1"); !strings.Contains(got, "remote") {
		t.Fatal(got)
	}
}
