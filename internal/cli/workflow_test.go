package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"mpcm/internal/core"
	"mpcm/internal/testprovider"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestWorkflow(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	t.Setenv("MPCM_CONFIG", filepath.Join(t.TempDir(), "config.yaml"))
	service, err := testprovider.New(path)
	if err != nil {
		t.Fatal(err)
	}
	run := func(input string, args ...string) []byte {
		t.Helper()
		var out, stderr bytes.Buffer
		if code := ExecuteWithService(args, strings.NewReader(input), &out, &stderr, service); code != 0 {
			t.Fatalf("%v: %s", args, stderr.String())
		}
		return out.Bytes()
	}
	section := filepath.Join(t.TempDir(), "api.txt")
	if err := os.WriteFile(section, []byte("details"), 0600); err != nil {
		t.Fatal(err)
	}
	run("overall", "design", "put", "--overview", "-", "--section", "api="+section)
	run("implement", "task", "create", "--title", "API", "--description", "-")
	var lease struct {
		Credential string `json:"credential"`
		Fence      uint64 `json:"fence"`
	}
	if err := json.Unmarshal(run("", "task", "lease", "claim", "1", "--owner", "agent"), &lease); err != nil {
		t.Fatal(err)
	}
	fence := fmt.Sprint(lease.Fence)
	run("", "task", "refs", "1", "--version", "1", "--ref", "api", "--credential", lease.Credential, "--fence", fence)
	run("", "task", "transition", "1", "--actor", "agent", "--version", "2", "--from", "todo", "--to", "doing", "--credential", lease.Credential, "--fence", fence)
	result := string(run("", "task", "context", "1"))
	if !strings.Contains(result, "overall") || !strings.Contains(result, "details") {
		t.Fatal(result)
	}
	run("", "task", "transition", "1", "--actor", "agent", "--version", "3", "--from", "doing", "--to", "done", "--credential", lease.Credential, "--fence", fence)
	if result = string(run("", "task", "get", "1")); !strings.Contains(result, "status: done") {
		t.Fatal(result)
	}
}

func TestLeaseRecoveryWorkflow(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	t.Setenv("MPCM_CONFIG", filepath.Join(t.TempDir(), "config.yaml"))
	service, err := testprovider.New(path)
	if err != nil {
		t.Fatal(err)
	}
	run := func(want int, args ...string) []byte {
		t.Helper()
		var out, stderr bytes.Buffer
		if code := ExecuteWithService(args, strings.NewReader(""), &out, &stderr, service); code != want {
			t.Fatalf("%v: code %d: %s", args, code, stderr.String())
		}
		return out.Bytes()
	}
	run(0, "task", "create", "--title", "test")
	var lease struct {
		Credential string `json:"credential"`
		Fence      uint64 `json:"fence"`
	}
	if err := json.Unmarshal(run(0, "task", "lease", "claim", "1", "--owner", "agent"), &lease); err != nil {
		t.Fatal(err)
	}
	fence := fmt.Sprint(lease.Fence)
	run(1, "task", "transition", "1", "--actor", "agent", "--version", "1", "--from", "todo", "--to", "doing", "--credential", "wrong", "--fence", fence)
	run(0, "task", "lease", "renew", "1", "--owner", "agent", "--credential", lease.Credential, "--fence", fence)
	// A backend error leaves the task in recovery, even if its outcome is unknown.
	run(1, "task", "transition", "1", "--actor", "agent", "--version", "wrong", "--from", "todo", "--to", "doing", "--credential", lease.Credential, "--fence", fence)
	run(1, "task", "lease", "claim", "1", "--owner", "other")
	var record struct {
		Session string `json:"session_id"`
		State   string `json:"state"`
	}
	if err := json.Unmarshal(run(0, "task", "lease", "get", "1"), &record); err != nil {
		t.Fatal(err)
	}
	if record.State != "recovery_required" {
		t.Fatalf("unexpected state %s", record.State)
	}
	run(1, "task", "lease", "finish-recovery", "1", "--confirm-reconciled")
	run(1, "task", "lease", "recover", "1", "--session", record.Session, "--actor", "user", "--reason", "stopped")
	run(0, "task", "lease", "recover", "1", "--session", record.Session, "--actor", "user", "--reason", "stopped", "--confirm-stopped")
	run(1, "task", "lease", "finish-recovery", "1")
	run(0, "task", "lease", "finish-recovery", "1", "--confirm-reconciled")
	run(0, "task", "lease", "claim", "1", "--owner", "other")
}

func TestYAMLTaskProviderWithCoordination(t *testing.T) {
	dir := t.TempDir()
	tasks := filepath.Join(dir, "tasks.yaml")
	repo := filepath.Join(dir, "coord.git")
	t.Setenv("MPCM_CONFIG", filepath.Join(dir, "config", "providers.yaml"))
	if out, err := exec.Command("git", "init", "--bare", repo).CombinedOutput(); err != nil {
		t.Fatalf("%s: %v", out, err)
	}
	run := func(want int, args ...string) []byte {
		t.Helper()
		var out, stderr bytes.Buffer
		if code := ExecuteWithService(args, strings.NewReader(""), &out, &stderr, core.Service{}); code != want {
			t.Fatalf("%v: %s", args, stderr.String())
		}
		return out.Bytes()
	}
	run(0, "provider", "task", "connect", "yaml", "--path", tasks)
	run(0, "provider", "coordination", "connect", "git", "--path", repo)
	run(1, "provider", "coordination", "connect", "git", "--path", filepath.Join(dir, "missing"))
	run(0, "task", "create", "--title", "YAML task")
	var lease struct {
		Credential string `json:"credential"`
		Fence      uint64 `json:"fence"`
	}
	if err := json.Unmarshal(run(0, "task", "lease", "claim", "1", "--owner", "agent"), &lease); err != nil {
		t.Fatal(err)
	}
	run(1, "task", "transition", "1", "--actor", "agent", "--version", "1", "--from", "todo", "--to", "doing", "--credential", "wrong", "--fence", fmt.Sprint(lease.Fence))
	run(0, "task", "transition", "1", "--actor", "agent", "--version", "1", "--from", "todo", "--to", "doing", "--credential", lease.Credential, "--fence", fmt.Sprint(lease.Fence))
	if got := string(run(0, "task", "get", "1")); !strings.Contains(got, "status: doing") {
		t.Fatal(got)
	}
	if _, err := os.Stat(tasks); err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(dir, "other.yaml")
	run(0, "provider", "task", "connect", "yaml", "--path", other)
	if got := string(run(0, "task", "list")); got != "" {
		t.Fatalf("switched provider returned old tasks: %q", got)
	}
}

func TestProviderConnectPromptsAndKeepsPreviousOnFailure(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("MPCM_CONFIG", filepath.Join(dir, "config.yaml"))
	target := filepath.Join(dir, "tasks.yaml")
	run := func(input string, args ...string) (int, string, string) {
		var out, stderr bytes.Buffer
		code := ExecuteWithService(args, strings.NewReader(input), &out, &stderr, core.Service{})
		return code, out.String(), stderr.String()
	}
	code, out, errout := run(target+"\n", "provider", "task", "connect", "yaml")
	if code != 0 || !strings.Contains(out, "YAML task file path:") {
		t.Fatalf("code %d %q %q", code, out, errout)
	}
	code, _, errout = run("", "task", "create", "--title", "kept")
	if code != 0 {
		t.Fatal(errout)
	}
	code, _, _ = run("", "provider", "task", "connect", "yaml", "--path", dir)
	if code == 0 {
		t.Fatal("directory accepted")
	}
	code, out, errout = run("", "task", "list")
	if code != 0 || !strings.Contains(out, "kept") {
		t.Fatalf("config changed: %d %q %q", code, out, errout)
	}
	code, _, _ = run("", "provider", "task", "connect", "yaml", "--unknown", "value")
	if code == 0 {
		t.Fatal("unknown provider option accepted")
	}
}
