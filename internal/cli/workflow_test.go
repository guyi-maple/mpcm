package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"mpcm/internal/core"
	"mpcm/internal/gitcoordination"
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
	run("", "iteration", "create", "iter", "--name", "Test")
	run("", "iteration", "current", "iter")
	run("overall", "design", "put", "--overview", "-", "--section", "api="+section)
	run("implement", "--iteration", "iter", "task", "create", "--title", "API", "--description-file", "-")
	var lease struct {
		Credential string `json:"credential"`
		Fence      uint64 `json:"fence"`
	}
	if err := json.Unmarshal(run("", "task", "lease", "claim", "1", "--owner", "agent", "--formt-json"), &lease); err != nil {
		t.Fatal(err)
	}
	fence := fmt.Sprint(lease.Fence)
	run("", "task", "refs", "1", "--version", "1", "--ref", "api", "--credential", lease.Credential, "--fence", fence)
	run("", "task", "transition", "1", "--actor", "agent", "--version", "1", "--from", "todo", "--to", "doing", "--credential", lease.Credential, "--fence", fence)
	result := string(run("", "task", "context", "1"))
	if !strings.Contains(result, "overall") || !strings.Contains(result, "details") {
		t.Fatal(result)
	}
	run("", "task", "transition", "1", "--actor", "agent", "--version", "2", "--from", "doing", "--to", "done", "--credential", lease.Credential, "--fence", fence)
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
	run(0, "iteration", "create", "iter", "--name", "Test")
	run(0, "iteration", "current", "iter")
	run(0, "--iteration", "iter", "task", "create", "--title", "test")
	var lease struct {
		Credential string `json:"credential"`
		Fence      uint64 `json:"fence"`
	}
	if err := json.Unmarshal(run(0, "task", "lease", "claim", "1", "--owner", "agent", "--formt-json"), &lease); err != nil {
		t.Fatal(err)
	}
	fence := fmt.Sprint(lease.Fence)
	run(1, "task", "transition", "1", "--actor", "agent", "--version", "1", "--from", "todo", "--to", "doing", "--credential", "wrong", "--fence", fence)
	run(0, "task", "lease", "renew", "1", "--owner", "agent", "--credential", lease.Credential, "--fence", fence)
	// 已知未执行的版本冲突不需要恢复；模拟一次结果未知的后端写入。
	run(1, "task", "transition", "1", "--actor", "agent", "--version", "wrong", "--from", "todo", "--to", "doing", "--credential", lease.Credential, "--fence", fence)
	reservation, err := service.Coordination.BeginWrite(context.Background(), "1", lease.Credential, lease.Fence)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = service.Coordination.EndWrite(context.Background(), "1", reservation.OperationID, false); err != nil {
		t.Fatal(err)
	}
	run(1, "task", "lease", "claim", "1", "--owner", "other")
	var record struct {
		Session string `json:"session_id"`
		State   string `json:"state"`
	}
	if err := json.Unmarshal(run(0, "task", "lease", "get", "1", "--formt-json"), &record); err != nil {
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
	t.Chdir(dir)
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
	run(0, "iteration", "create", "iter", "--name", "Test")
	run(0, "iteration", "current", "iter")
	run(0, "--iteration", "iter", "task", "create", "--title", "YAML task")
	var lease struct {
		Credential string `json:"credential"`
		Fence      uint64 `json:"fence"`
	}
	if err := json.Unmarshal(run(0, "task", "lease", "claim", "1", "--owner", "agent", "--formt-json"), &lease); err != nil {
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
	t.Chdir(dir)
	t.Setenv("MPCM_CONFIG", filepath.Join(dir, "config.yaml"))
	service := testIterationCoordination(t)
	target := filepath.Join(dir, "tasks.yaml")
	run := func(input string, args ...string) (int, string, string) {
		var out, stderr bytes.Buffer
		code := ExecuteWithService(args, strings.NewReader(input), &out, &stderr, service)
		return code, out.String(), stderr.String()
	}
	code, out, errout := run(target+"\n", "provider", "task", "connect", "yaml")
	if code != 0 || !strings.Contains(out, "YAML task file path:") {
		t.Fatalf("code %d %q %q", code, out, errout)
	}
	code, _, errout = run("", "iteration", "create", "iter", "--name", "Test")
	if code != 0 {
		t.Fatal(errout)
	}
	code, _, errout = run("", "--iteration", "iter", "task", "create", "--title", "kept")
	if code != 0 {
		t.Fatal(errout)
	}
	code, _, _ = run("", "provider", "task", "connect", "yaml", "--path", dir)
	if code == 0 {
		t.Fatal("directory accepted")
	}
	code, out, errout = run("", "--iteration", "iter", "task", "list")
	if code != 0 || !strings.Contains(out, "kept") {
		t.Fatalf("config changed: %d %q %q", code, out, errout)
	}
	code, _, _ = run("", "provider", "task", "connect", "yaml", "--unknown", "value")
	if code == 0 {
		t.Fatal("unknown provider option accepted")
	}
}

func TestProviderSpecificCommandsAndHelp(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	t.Setenv("MPCM_CONFIG", filepath.Join(dir, "config.yaml"))
	run := func(args ...string) (int, string, string) {
		var out, stderr bytes.Buffer
		code := ExecuteWithService(args, strings.NewReader(""), &out, &stderr, core.Service{})
		return code, out.String(), stderr.String()
	}
	if code, out, err := run("provider", "task", "info"); code != 0 || !strings.Contains(out, filepath.Join(dir, ".mpcm", "tasks.yaml")) {
		t.Fatalf("default provider info: %d %q %q", code, out, err)
	}
	if code, out, err := run("provider", "task", "connect", "yaml", "--help"); code != 0 || !strings.Contains(out, "path") {
		t.Fatalf("provider connect help: %d %q %q", code, out, err)
	}
	path := filepath.Join(dir, "custom-tasks.yaml")
	if code, _, err := run("provider", "task", "connect", "yaml", "--path", path); code != 0 {
		t.Fatal(err)
	}
	if code, out, err := run("provider", "task", "--help"); code != 0 || !strings.Contains(out, "YAML task provider") {
		t.Fatalf("provider help: %d %q %q", code, out, err)
	}
	if code, out, err := run("provider", "task", "info"); code != 0 || !strings.Contains(out, path) {
		t.Fatalf("provider info: %d %q %q", code, out, err)
	}
	if code, out, err := run("provider", "task", "info", "--help"); code != 0 || !strings.Contains(out, "Usage:") {
		t.Fatalf("command help: %d %q %q", code, out, err)
	}
	if code, _, _ := run("provider", "task", "unknown"); code == 0 {
		t.Fatal("unknown command accepted")
	}
	repo := filepath.Join(dir, "coord.git")
	if out, err := exec.Command("git", "init", "--bare", repo).CombinedOutput(); err != nil {
		t.Fatalf("%s: %v", out, err)
	}
	if code, _, err := run("provider", "coordination", "connect", "git", "--path", repo); code != 0 {
		t.Fatal(err)
	}
	if code, out, err := run("provider", "coordination", "info"); code != 0 || !strings.Contains(out, repo) {
		t.Fatalf("git info: %d %q %q", code, out, err)
	}
}

func TestConfiguredDesignReferences(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("MPCM_CONFIG", filepath.Join(dir, "settings", "providers.yaml"))
	repo := filepath.Join(dir, "coord.git")
	if out, err := exec.Command("git", "init", "--bare", repo).CombinedOutput(); err != nil {
		t.Fatalf("%s %v", out, err)
	}
	run := func(input string, want int, args ...string) string {
		t.Helper()
		var out, stderr bytes.Buffer
		code := ExecuteWithService(args, strings.NewReader(input), &out, &stderr, core.Service{})
		if code != want {
			t.Fatalf("%v: %s", args, stderr.String())
		}
		return out.String()
	}
	tasksPath := filepath.Join(dir, "tasks.yaml")
	run("", 0, "provider", "task", "connect", "yaml", "--path", tasksPath)
	run("", 0, "provider", "coordination", "connect", "git", "--path", repo)
	storageDir := filepath.Join(dir, "custom-storage")
	run("", 0, "provider", "storage", "connect", "file", "--path", storageDir)
	if out := run("", 0, "provider", "storage", "info"); !strings.Contains(out, storageDir) {
		t.Fatal(out)
	}
	section := filepath.Join(dir, "api.txt")
	if err := os.WriteFile(section, []byte("API details"), 0600); err != nil {
		t.Fatal(err)
	}
	run("", 0, "iteration", "create", "iter", "--name", "Test")
	run("", 0, "iteration", "current", "iter")
	run("Overview", 0, "design", "put", "--overview", "-", "--section", "api="+section)
	run("", 0, "--iteration", "iter", "task", "create", "--title", "task")
	var lease struct {
		Credential string `json:"credential"`
		Fence      uint64 `json:"fence"`
	}
	if err := json.Unmarshal([]byte(run("", 0, "task", "lease", "claim", "1", "--owner", "a", "--formt-json")), &lease); err != nil {
		t.Fatal(err)
	}
	run("", 1, "task", "refs", "1", "--version", "1", "--ref", "api", "--credential", "wrong", "--fence", fmt.Sprint(lease.Fence))
	run("", 0, "task", "refs", "1", "--version", "1", "--ref", "api", "--credential", lease.Credential, "--fence", fmt.Sprint(lease.Fence))
	got := run("", 0, "task", "context", "1")
	if !strings.Contains(got, "API details") || !strings.Contains(got, "Overview") {
		t.Fatal(got)
	}
	for _, file := range []string{"design.yaml", "designrefs.yaml"} {
		if matches, err := filepath.Glob(filepath.Join(storageDir, "iterations", "*", file)); err != nil || len(matches) != 1 {
			t.Fatalf("missing %s: %v", file, err)
		}
	}
	other := filepath.Join(dir, "other-storage")
	if err := os.Mkdir(other, 0700); err != nil {
		t.Fatal(err)
	}
	// 存储目录里的同名文件不能影响 CLI 的连接配置。
	otherConfig := filepath.Join(other, "providers.yaml")
	otherContents := []byte("unrelated: [")
	if err := os.WriteFile(otherConfig, otherContents, 0600); err != nil {
		t.Fatal(err)
	}
	run("", 0, "provider", "storage", "connect", "file", "--path", other)
	if got := run("", 0, "provider", "storage", "info"); !strings.Contains(got, other) {
		t.Fatal(got)
	}
	if got := run("", 0, "provider", "task", "info"); !strings.Contains(got, tasksPath) {
		t.Fatal(got)
	}
	if got := run("", 0, "provider", "coordination", "info"); !strings.Contains(got, repo) {
		t.Fatal(got)
	}
	run("", 1, "design", "get")
	run("", 0, "provider", "storage", "connect", "file", "--path", storageDir)
	if got, err := os.ReadFile(otherConfig); err != nil || !bytes.Equal(got, otherContents) {
		t.Fatalf("storage directory config changed: %q, %v", got, err)
	}
	if got := run("", 0, "task", "context", "1"); !strings.Contains(got, "API details") {
		t.Fatal(got)
	}
}

func TestIterationDesignSelection(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	t.Setenv("MPCM_CONFIG", filepath.Join(dir, "providers.yaml"))
	service := testIterationCoordination(t)
	run := func(input string, want int, args ...string) string {
		t.Helper()
		var out, stderr bytes.Buffer
		if code := ExecuteWithService(args, strings.NewReader(input), &out, &stderr, service); code != want {
			t.Fatalf("%v: %s", args, stderr.String())
		}
		return out.String()
	}
	run("", 0, "iteration", "create", "a", "--name", "A")
	run("", 0, "iteration", "create", "b", "--name", "B")
	run("design A", 0, "--iteration", "a", "design", "put", "--overview", "-")
	run("design B", 0, "--iteration", "b", "design", "put", "--overview", "-")
	if got := run("", 0, "--iteration", "a", "design", "get"); !strings.Contains(got, "design A") || strings.Contains(got, "design B") {
		t.Fatal(got)
	}
	run("", 1, "--iteration", "missing", "design", "get")
}

func TestCreateRequiresIterationAndAssociatesTask(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	t.Setenv("MPCM_CONFIG", filepath.Join(dir, "config.yaml"))
	service := testIterationCoordination(t)
	var out, stderr bytes.Buffer
	run := func(want int, args ...string) string {
		t.Helper()
		out.Reset()
		stderr.Reset()
		if got := ExecuteWithService(args, strings.NewReader(""), &out, &stderr, service); got != want {
			t.Fatalf("%v: %s", args, stderr.String())
		}
		return out.String()
	}
	run(0, "provider", "task", "connect", "yaml", "--path", filepath.Join(dir, "tasks.yaml"))
	run(1, "task", "create", "--title", "unassigned")
	run(1, "task", "list")
	run(0, "iteration", "create", "one", "--name", "One")
	run(0, "iteration", "create", "two", "--name", "Two")
	run(0, "--iteration", "one", "task", "create", "--title", "associated")
	if got := run(0, "--iteration", "one", "task", "list"); !strings.Contains(got, "associated") {
		t.Fatal(got)
	}
	if got := run(0, "--iteration", "two", "task", "list"); got != "" {
		t.Fatalf("other iteration has task: %s", got)
	}
	run(1, "--iteration", "missing", "task", "create", "--title", "invalid")
}

func TestCurrentIterationPersistsForTaskCreation(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	t.Setenv("MPCM_CONFIG", filepath.Join(dir, "providers.yaml"))
	service := testIterationCoordination(t)
	run := func(want int, args ...string) string {
		t.Helper()
		var out, stderr bytes.Buffer
		if got := ExecuteWithService(args, strings.NewReader(""), &out, &stderr, service); got != want {
			t.Fatalf("%v: %s", args, stderr.String())
		}
		return out.String()
	}
	run(0, "provider", "task", "connect", "yaml", "--path", filepath.Join(dir, "tasks.yaml"))
	run(0, "iteration", "create", "one", "--name", "One")
	run(0, "iteration", "create", "two", "--name", "Two")
	run(1, "task", "create", "--title", "not created")
	run(1, "iteration", "current", "missing")
	run(1, "task", "create", "--title", "still not created")
	run(0, "iteration", "current", "one")
	run(0, "task", "create", "--title", "first")
	if got := run(0, "task", "list"); !strings.Contains(got, "first") {
		t.Fatal(got)
	}
	run(0, "iteration", "current", "two")
	run(1, "task", "get", "1")
	run(1, "task", "lease", "claim", "1", "--owner", "other")
	if got := run(0, "task", "list"); got != "" {
		t.Fatal(got)
	}
	run(0, "task", "create", "--title", "second")
	if got := run(0, "task", "list"); !strings.Contains(got, "second") || strings.Contains(got, "first") {
		t.Fatal(got)
	}
	run(1, "iteration", "current", "missing")
	if got := run(0, "task", "list"); !strings.Contains(got, "second") {
		t.Fatal(got)
	}
}

func TestCompletedTaskCannotBeClaimedOrModified(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("MPCM_CONFIG", filepath.Join(dir, "config.yaml"))
	state := filepath.Join(dir, "test.json")
	svc, err := testprovider.New(state)
	if err != nil {
		t.Fatal(err)
	}
	run := func(want int, args ...string) string {
		t.Helper()
		var out, stderr bytes.Buffer
		if got := ExecuteWithService(args, strings.NewReader(""), &out, &stderr, svc); got != want {
			t.Fatalf("%v: %s", args, stderr.String())
		}
		return out.String()
	}
	run(0, "iteration", "create", "i", "--name", "I")
	run(0, "iteration", "current", "i")
	run(0, "task", "create", "--title", "task")
	run(1, "iteration", "archive", "check", "i")
	var lease struct {
		Credential string `json:"credential"`
		Fence      uint64 `json:"fence"`
	}
	if err := json.Unmarshal([]byte(run(0, "task", "lease", "claim", "1", "--owner", "a", "--formt-json")), &lease); err != nil {
		t.Fatal(err)
	}
	f := fmt.Sprint(lease.Fence)
	run(0, "task", "transition", "1", "--actor", "a", "--version", "1", "--from", "todo", "--to", "doing", "--credential", lease.Credential, "--fence", f)
	run(0, "task", "transition", "1", "--actor", "a", "--version", "2", "--from", "doing", "--to", "done", "--credential", lease.Credential, "--fence", f)
	run(1, "task", "transition", "1", "--actor", "a", "--version", "3", "--from", "done", "--to", "doing", "--credential", lease.Credential, "--fence", f)
	run(1, "task", "lease", "claim", "1", "--owner", "b")
	run(0, "iteration", "archive", "check", "i")
}

func testIterationCoordination(t *testing.T) core.Service {
	t.Helper()
	repo := filepath.Join(t.TempDir(), "coord.git")
	if out, err := exec.Command("git", "init", "--bare", repo).CombinedOutput(); err != nil {
		t.Fatalf("%s: %v", out, err)
	}
	return core.Service{Coordination: gitcoordination.Provider{Repo: repo}}
}
