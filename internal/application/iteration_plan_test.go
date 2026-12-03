package application

import (
	"context"
	"testing"
)

func TestApplyIterationPlan(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	project := []byte("schemaVersion: 1\nid: demo\nname: Demo\nobjective: test\ntechnology: {}\nconstraints: []\niterations: []\n")
	if _, err := Init(ctx, root, project); err != nil {
		t.Fatal(err)
	}
	if err := CreateIteration(ctx, root, "it", "Iteration"); err != nil {
		t.Fatal(err)
	}
	hashes, err := ReadModuleHashes(ctx, root, "it")
	if err != nil {
		t.Fatal(err)
	}
	design := []byte("## Feature\n<!-- pcm:section=feature -->\nFeature design.\n")
	tasks := []byte("schemaVersion: 1\niterationId: it\ntasks:\n  - id: A\n    title: Implement\n    description: Implement feature\n    designRefs:\n      - iteration: it\n        section: feature\n    acceptanceCriteria: []\n")
	if err = ApplyIterationPlan(ctx, root, "it", design, tasks, hashes.DesignHash, hashes.TasksHash); err != nil {
		t.Fatal(err)
	}
	if err = Validate(ctx, root); err != nil {
		t.Fatal(err)
	}
	if err = ApplyIterationPlan(ctx, root, "it", design, tasks, hashes.DesignHash, hashes.TasksHash); err != ErrConflict {
		t.Fatalf("expected conflict, got %v", err)
	}
	hashes, err = ReadModuleHashes(ctx, root, "it")
	if err != nil {
		t.Fatal(err)
	}
	invalid := []byte("schemaVersion: 1\niterationId: it\ntasks: []\n")
	if err = ApplyIterationPlan(ctx, root, "it", design, invalid, hashes.DesignHash, hashes.TasksHash); err == nil {
		t.Fatal("removed existing task")
	}
}
