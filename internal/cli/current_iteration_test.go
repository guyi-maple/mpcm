package cli

import (
	"bytes"
	"context"
	"mpcm/internal/application"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCurrentIterationDefaultsAndOverride(t *testing.T) {
	root := t.TempDir()
	input := filepath.Join(root, "project.yaml")
	project := "schemaVersion: 1\nid: demo\nname: Demo\nobjective: test\ntechnology: {}\nconstraints: []\niterations: []\n"
	if err := os.WriteFile(input, []byte(project), 0600); err != nil {
		t.Fatal(err)
	}
	run := func(args ...string) string {
		t.Helper()
		var out, diag bytes.Buffer
		code := ExecuteWithInput(append([]string{"--root", root, "--format", "json"}, args...), strings.NewReader(""), &out, &diag)
		if code != 0 {
			t.Fatalf("%v: %s %s", args, out.String(), diag.String())
		}
		return out.String()
	}
	run("init", "--file", input)
	run("iteration", "create", "one", "--name", "One")
	run("iteration", "create", "two", "--name", "Two")
	if out := run("iteration", "current"); !strings.Contains(out, `"id":"two"`) {
		t.Fatal(out)
	}
	for _, id := range []string{"one", "two"} {
		h, err := application.ReadModuleHashes(context.Background(), root, id)
		if err != nil {
			t.Fatal(err)
		}
		plan := []byte("schemaVersion: 1\niterationId: " + id + "\ntasks:\n  - id: " + id + "-task\n    title: " + id + " task\n    description: test\n    designRefs: []\n    acceptanceCriteria: []\n")
		if err = application.ApplyIterationPlan(context.Background(), root, id, []byte("# Design\n"), plan, h.DesignHash, h.TasksHash); err != nil {
			t.Fatal(err)
		}
	}
	run("iteration", "use", "one")
	if out := run("iteration", "current"); !strings.Contains(out, `"id":"one"`) {
		t.Fatal(out)
	}
	if out := run("task", "list"); !strings.Contains(out, "one-task") || strings.Contains(out, "two-task") {
		t.Fatal(out)
	}
	if out := run("task", "list", "--iteration", "two"); !strings.Contains(out, "two-task") || strings.Contains(out, "one-task") {
		t.Fatal(out)
	}
}
