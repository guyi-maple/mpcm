package application

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestFileStorePersistsEachTaskIndependently(t *testing.T) {
	root := t.TempDir()
	project := []byte("schemaVersion: 1\nid: demo\nname: Demo\nobjective: test\ntechnology: {}\nconstraints: []\nmodules:\n  - id: core\n    name: Core\n    dependencies: []\n")
	if _, err := Init(context.Background(), root, project); err != nil {
		t.Fatal(err)
	}
	design := []byte("# Core\n\n## Task\n<!-- pcm:section=task -->\nBody\n")
	tasks := []byte("schemaVersion: 1\nmoduleId: core\ntasks:\n  - id: T-1\n    title: task\n    description: task body\n    designRefs:\n      - module: core\n        section: task\n    acceptanceCriteria: []\n")
	if err := ImportModule(context.Background(), root, "core", design, tasks); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, ".project", "modules", "core", "task-T-1.yaml")
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("independent task YAML was not created: %v", err)
	}
	change, err := Claim(context.Background(), root, "T-1", "agent", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if change.Version != 2 || change.SessionID == "" {
		t.Fatalf("unexpected claim: %#v", change)
	}
	got, err := GetTask(context.Background(), root, "T-1")
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != "running" || got.State.Owner != "agent" {
		t.Fatalf("state was not persisted in task YAML: %#v", got.State)
	}
}
