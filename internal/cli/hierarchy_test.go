package cli

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"mpcm/internal/core"
	"mpcm/internal/filestorage"
	"mpcm/internal/gitcoordination"
	"mpcm/internal/yamltask"
	"os/exec"
)

func TestTaskHierarchyWorkflow(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("MPCM_CONFIG", filepath.Join(dir, "config.yaml"))
	repo := filepath.Join(dir, "coord.git")
	if out, err := exec.Command("git", "init", "--bare", repo).CombinedOutput(); err != nil {
		t.Fatalf("%s: %v", out, err)
	}
	svc := core.Service{Tasks: yamltask.Provider{Path: filepath.Join(dir, "tasks.yaml")}, Coordination: gitcoordination.Provider{Repo: repo}, Storage: filestorage.Provider{Dir: filepath.Join(dir, "store")}, TaskNamespace: "yaml:test"}
	run := func(want int, args ...string) string {
		t.Helper()
		var out, errout bytes.Buffer
		code := ExecuteWithService(args, strings.NewReader(""), &out, &errout, svc)
		if code != want {
			t.Fatalf("%v: code=%d %s", args, code, errout.String())
		}
		return out.String() + errout.String()
	}
	run(0, "iteration", "create", "one", "--name", "One")
	run(0, "iteration", "current", "one")
	run(0, "task", "create", "--title", "root")
	run(0, "task", "create", "--title", "child-a", "--parent", "1")
	run(0, "task", "create", "--title", "child-b", "--parent", "1")
	run(0, "task", "create", "--title", "grandchild", "--parent", "2")
	run(0, "task", "create", "--title", "great-grandchild", "--parent", "4")
	if got := run(0, "task", "get", "5"); !strings.Contains(got, "parent: 4") {
		t.Fatal(got)
	}
	got := run(0, "task", "tree", "1")
	for _, line := range []string{"1\ttodo\t\"root\"", "  2\ttodo\t\"child-a\"", "    4\ttodo\t\"grandchild\"", "      5\ttodo\t\"great-grandchild\"", "  3\ttodo\t\"child-b\""} {
		if !strings.Contains(got, line) {
			t.Fatalf("missing %q in %s", line, got)
		}
	}
	got = run(0, "task", "children", "1")
	if !strings.Contains(got, "child-a") || !strings.Contains(got, "child-b") || strings.Contains(got, "grandchild") {
		t.Fatal(got)
	}
	run(1, "task", "create", "--title", "missing", "--parent", "999")
	run(0, "iteration", "create", "two", "--name", "Two")
	run(0, "iteration", "current", "two")
	run(1, "task", "create", "--title", "cross", "--parent", "1")
	run(1, "iteration", "add-task", "two", "2")
	reopened := yamltask.Provider{Path: filepath.Join(dir, "tasks.yaml")}
	gotTask, err := reopened.Get(context.Background(), "5")
	if err != nil || gotTask.ParentID != "4" {
		t.Fatalf("%+v %v", gotTask, err)
	}
	if _, err = os.Stat(filepath.Join(dir, "tasks.yaml")); err != nil {
		t.Fatal(err)
	}
}

func TestHierarchyCycleDetection(t *testing.T) {
	tasks := []core.Task{{ID: "a", ParentID: "b"}, {ID: "b", ParentID: "a"}}
	for _, id := range []string{"", "a"} {
		var out bytes.Buffer
		if err := printTaskTree(&out, tasks, id); err == nil {
			t.Fatal(fmt.Sprintf("cycle accepted for root %q", id))
		}
	}
}
