package application

import (
	"context"
	"errors"
	"strings"
	"testing"

	"mpcm/internal/repository"
)

func TestReplaceDesign(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	project := []byte("schemaVersion: 1\nid: demo\nname: Demo\nobjective: test\ntechnology: {}\nconstraints: []\niterations:\n  - id: core\n    name: Core\n    dependencies: []\n")
	design := []byte("## Old\n<!-- pcm:section=old -->\nold\n")
	tasks := []byte("schemaVersion: 1\niterationId: core\ntasks:\n  - id: A\n    title: A\n    description: body\n    designRefs:\n      - iteration: core\n        section: old\n    acceptanceCriteria: []\n")
	if _, err := Init(ctx, root, project); err != nil {
		t.Fatal(err)
	}
	if err := ImportModule(ctx, root, "core", design, tasks); err != nil {
		t.Fatal(err)
	}
	hashes, err := ReadModuleHashes(ctx, root, "core")
	if err != nil {
		t.Fatal(err)
	}
	replacement := []byte("## New\n<!-- pcm:section=new -->\nnew\n")
	newTasks := []byte(strings.ReplaceAll(string(tasks), "section: old", "section: new"))
	if err := ReplaceDesign(ctx, root, "core", replacement, newTasks, "stale", hashes.TasksHash); !errors.Is(err, ErrConflict) {
		t.Fatalf("expected conflict, got %v", err)
	}
	if err := ReplaceDesign(ctx, root, "core", replacement, tasks, hashes.DesignHash, hashes.TasksHash); err == nil {
		t.Fatal("expected invalid reference")
	}
	before, _, err := repository.ReadTask(root, "core", "A")
	if err != nil {
		t.Fatal(err)
	}
	if err := ReplaceDesign(ctx, root, "core", replacement, newTasks, hashes.DesignHash, hashes.TasksHash); err != nil {
		t.Fatal(err)
	}
	after, _, err := repository.ReadTask(root, "core", "A")
	if err != nil {
		t.Fatal(err)
	}
	if after.State.Version != before.State.Version || after.State.Status != before.State.Status || after.DesignRefs[0].Section != "new" {
		t.Fatalf("unexpected task: %+v", after)
	}
	current, err := ReadModuleHashes(ctx, root, "core")
	if err != nil {
		t.Fatal(err)
	}
	if current.DesignHash == hashes.DesignHash || current.TasksHash == hashes.TasksHash {
		t.Fatal("hashes did not change")
	}
	if err := ReplaceDesign(ctx, root, "core", replacement, newTasks, hashes.DesignHash, hashes.TasksHash); !errors.Is(err, ErrConflict) {
		t.Fatalf("expected stale conflict, got %v", err)
	}
}
