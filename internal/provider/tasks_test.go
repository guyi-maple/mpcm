package provider

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"mpcm/internal/application"
	"mpcm/internal/domain"
	"mpcm/internal/provider/ones"
)

func TestFileTaskListContract(t *testing.T) {
	root := t.TempDir()
	ctx := context.Background()
	project := []byte("schemaVersion: 1\nid: demo\nname: Demo\nobjective: test\ntechnology: {}\nconstraints: []\niterations:\n  - {id: core, name: Core, dependencies: []}\n")
	if _, err := application.Init(ctx, root, project); err != nil {
		t.Fatal(err)
	}
	design := []byte("# Design\n")
	tasks := []byte("schemaVersion: 1\niterationId: core\ntasks:\n  - {id: A, title: Test, description: body, designRefs: [], acceptanceCriteria: []}\n")
	if err := application.ImportModule(ctx, root, "core", design, tasks); err != nil {
		t.Fatal(err)
	}
	svc, err := OpenTasks(root)
	if err != nil {
		t.Fatal(err)
	}
	page, err := svc.ListTasks(ctx, "core", "pending", 10, "")
	if err != nil || len(page.Items) != 1 {
		t.Fatalf("%+v %v", page, err)
	}
	raw, err := json.Marshal(page.Items[0])
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err = json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"id", "iteration", "title", "status", "version", "ready"} {
		if _, ok := got[key]; !ok {
			t.Fatalf("missing %s: %s", key, raw)
		}
	}
	if err = os.MkdirAll(filepath.Join(root, ".mpcm-local"), 0700); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(root, ".mpcm-local", "provider"), []byte("ones.cn"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = OpenTasks(root); err != nil {
		t.Fatal(err)
	}
}
func TestNormalizedStatus(t *testing.T) {
	for _, tc := range []struct{ name, want string }{{"待开始", "pending"}, {"研发中", "running"}, {"开发完成", "completed"}, {"其他", "unknown"}} {
		if got := ones.NormalizedStatus(tc.name); got != tc.want {
			t.Errorf("%q got %q", tc.name, got)
		}
	}
}

func TestDetailAndClaimContractsHaveSameFields(t *testing.T) {
	task := domain.Task{ID: "A", Title: "Task", Description: "body", Dependencies: []string{}, DesignRefs: []domain.DesignRef{}, AcceptanceCriteria: []string{}}
	iteration := "core"
	version := 1
	state := domain.TaskState{Status: "pending", Version: 1}
	file := TaskDetail{Task: taskDefinition(task), Iteration: &iteration, Status: "pending", Version: &version, State: &state}
	remote := TaskDetail{Task: taskDefinition(task), Status: "pending"}
	checkKeys := func(a, b any) {
		t.Helper()
		left, _ := json.Marshal(a)
		right, _ := json.Marshal(b)
		var x, y map[string]json.RawMessage
		if json.Unmarshal(left, &x) != nil || json.Unmarshal(right, &y) != nil {
			t.Fatal("invalid JSON")
		}
		if len(x) != len(y) {
			t.Fatalf("different fields: %s %s", left, right)
		}
		for k := range x {
			if _, ok := y[k]; !ok {
				t.Fatalf("missing %s: %s", k, right)
			}
		}
	}
	checkKeys(file, remote)
	checkKeys(ClaimResult{ID: "A", Status: "running", Version: &version}, ClaimResult{ID: "A", Status: "running"})
}
