package application

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"mpcm/internal/repository"
)

func TestTaskIndexAndValidation(t *testing.T) {
	root := t.TempDir()
	project := []byte("schemaVersion: 1\nid: demo\nname: Demo\nobjective: test\ntechnology: {}\nconstraints: []\niterations:\n  - id: a\n    name: A\n    dependencies: []\n  - id: b\n    name: B\n    dependencies: []\n")
	if _, err := Init(context.Background(), root, project); err != nil {
		t.Fatal(err)
	}
	design := []byte("## Task\n<!-- pcm:section=task -->\nBody\n")
	tasks := func(module string) []byte {
		return []byte("schemaVersion: 1\niterationId: " + module + "\ntasks:\n  - id: T-1\n    title: Test\n    description: body\n    designRefs: []\n    acceptanceCriteria: []\n")
	}
	if err := ImportModule(context.Background(), root, "a", design, tasks("a")); err != nil {
		t.Fatal(err)
	}
	indexPath := filepath.Join(repository.ModuleDir(root, "a"), "tasks.yaml")
	index, err := os.ReadFile(indexPath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(index), "description") {
		t.Fatalf("index contains task body: %s", index)
	}
	if err := ImportModule(context.Background(), root, "b", design, tasks("b")); err == nil || !strings.Contains(err.Error(), "duplicate task ID") {
		t.Fatalf("duplicate ID: %v", err)
	}
	if _, err := repository.ReadModuleTasks(root, "a"); err != nil {
		t.Fatal(err)
	}
	taskPath := repository.TaskPath(root, "a", "T-1")
	original, err := os.ReadFile(taskPath)
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name   string
		mutate func() error
	}{
		{"title mismatch", func() error {
			return os.WriteFile(indexPath, []byte(strings.Replace(string(index), "title: Test", "title: Other", 1)), 0600)
		}},
		{"missing file", func() error { return os.Remove(taskPath) }},
		{"extra file", func() error {
			return os.WriteFile(filepath.Join(repository.ModuleDir(root, "a"), "task-extra.yaml"), original, 0600)
		}},
		{"invalid task", func() error {
			return os.WriteFile(taskPath, []byte(strings.Replace(string(original), "description: body", "description: ''", 1)), 0600)
		}},
		{"legacy index", func() error { return os.WriteFile(indexPath, tasks("a"), 0600) }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := os.WriteFile(indexPath, index, 0600); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(taskPath, original, 0600); err != nil {
				t.Fatal(err)
			}
			_ = os.Remove(filepath.Join(repository.ModuleDir(root, "a"), "task-extra.yaml"))
			if err := tc.mutate(); err != nil {
				t.Fatal(err)
			}
			_, err := repository.ReadModuleTasks(root, "a")
			if err == nil {
				t.Fatal("expected validation failure")
			}
			if tc.name == "legacy index" && !strings.Contains(err.Error(), "backup and reinitialization") {
				t.Fatal(err)
			}
		})
	}
}
