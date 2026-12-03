package application

import (
	"context"
	"mpcm/internal/domain"
	"testing"
)

func TestSetTaskRefsBatchValidatesBeforeWriting(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	project := []byte("schemaVersion: 1\nid: demo\nname: Demo\nobjective: test\ntechnology: {}\nconstraints: []\niterations:\n  - {id: core, name: Core, dependencies: []}\n")
	if _, err := Init(ctx, root, project); err != nil {
		t.Fatal(err)
	}
	design := []byte("## Intro\n<!-- pcm:section=intro -->\nText\n")
	tasks := []byte("schemaVersion: 1\niterationId: core\ntasks:\n  - {id: A, title: A, description: body, designRefs: [], acceptanceCriteria: []}\n  - {id: B, title: B, description: body, designRefs: [], acceptanceCriteria: []}\n")
	if err := ImportModule(ctx, root, "core", design, tasks); err != nil {
		t.Fatal(err)
	}
	valid := []domain.DesignRef{{Module: "core", Section: "intro"}}
	invalid := []domain.DesignRef{{Module: "core", Section: "missing"}}
	if err := SetTaskRefsBatch(ctx, root, []TaskRefsUpdate{{ID: "A", Refs: valid}, {ID: "B", Refs: invalid}}); err == nil {
		t.Fatal("invalid reference accepted")
	}
	got, err := GetTask(ctx, root, "A")
	if err != nil || len(got.Task.DesignRefs) != 0 {
		t.Fatalf("partial write: %+v %v", got, err)
	}
	if err = SetTaskRefsBatch(ctx, root, []TaskRefsUpdate{{ID: "A", Refs: valid}, {ID: "B", Refs: valid}}); err != nil {
		t.Fatal(err)
	}
	got, err = GetTask(ctx, root, "A")
	if err != nil || len(got.Task.DesignRefs) != 1 || got.State.Version != 1 {
		t.Fatalf("unexpected result: %+v %v", got, err)
	}
}
