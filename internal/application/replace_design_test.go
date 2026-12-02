package application

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestReplaceDesignPreservesStateAndReindexes(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	project := []byte("schemaVersion: 1\nid: demo\nname: Demo\nobjective: Build\ntechnology: {}\nconstraints: []\nmodules:\n  - id: core\n    name: Core\n    dependencies: []\n")
	if _, e := Init(ctx, root, project); e != nil {
		t.Fatal(e)
	}
	design := []byte("## Old\n<!-- pcm:section=old -->\nold\n")
	tasks := []byte("schemaVersion: 1\nmoduleId: core\ntasks:\n  - id: A\n    title: A\n    description: A\n    designRefs: [{module: core, section: old}]\n    acceptanceCriteria: []\n")
	if e := ImportModule(ctx, root, "core", design, tasks); e != nil {
		t.Fatal(e)
	}
	if _, e := Claim(ctx, root, "A", "agent", time.Minute); e != nil {
		t.Fatal(e)
	}
	newDesign := []byte("## New\n<!-- pcm:section=new -->\nnew\n")
	newTasks := []byte("schemaVersion: 1\nmoduleId: core\ntasks:\n  - id: A\n    title: A\n    description: A\n    designRefs: [{module: core, section: new}]\n    acceptanceCriteria: []\n")
	if e := ReplaceDesign(ctx, root, "core", newDesign, newTasks, "bad", ProjectHash(tasks)); !errors.Is(e, ErrConflict) {
		t.Fatalf("错误哈希: %v", e)
	}
	if e := ReplaceDesign(ctx, root, "core", newDesign, newTasks, ProjectHash(design), ProjectHash(tasks)); e != nil {
		t.Fatal(e)
	}
	state, e := GetTask(ctx, root, "A")
	if e != nil || state.Status != "running" || state.Version != 2 {
		t.Fatalf("状态丢失: %+v %v", state, e)
	}
	c, e := BuildContext(ctx, root, "A", 6000)
	if e != nil || len(c.Sections) != 1 || c.Sections[0].Section != "new" {
		t.Fatalf("引用: %+v %v", c, e)
	}
	if e = Validate(ctx, root); e != nil {
		t.Fatal(e)
	}
}
