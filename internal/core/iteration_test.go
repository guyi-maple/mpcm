package core

import (
	"context"
	"testing"
)

func TestPrepareIterationArchive(t *testing.T) {
	iter := Iteration{ID: "i1", Name: "Iteration 1", State: "active"}
	design := Design{Overview: "overview", Sections: map[string]string{"api": "details"}}
	tasks := []Task{{ID: "2", Title: "B", Status: "done", DesignRefs: []string{"api"}}, {ID: "1", Title: "A", Status: "done"}}
	done := func(t Task) bool { return t.Status == "done" }
	a, err := PrepareIterationArchive(iter, design, tasks, done)
	if err != nil {
		t.Fatal(err)
	}
	if len(a.Changes) != 2 || a.Changes[0].TaskID != "1" || a.Changes[1].Sections["api"] != "details" {
		t.Fatalf("%+v", a)
	}
	tasks[0].Status = "doing"
	if _, err = PrepareIterationArchive(iter, design, tasks, done); err == nil {
		t.Fatal("unfinished task accepted")
	}
	tasks[0].Status = "done"
	tasks[0].DesignRefs = []string{"missing"}
	if _, err = PrepareIterationArchive(iter, design, tasks, done); err == nil {
		t.Fatal("missing section accepted")
	}
}

func TestArchivePhaseOrder(t *testing.T) {
	steps := []ArchivePhase{ArchiveFrozen, ArchiveSnapshotSaved, ArchiveTasksArchived, ArchiveSourcesCleaned, ArchiveCompleted}
	for i, p := range steps {
		if err := NextArchivePhase(p, p); err != nil {
			t.Fatal(err)
		}
		if i+1 < len(steps) {
			if err := NextArchivePhase(p, steps[i+1]); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := NextArchivePhase(ArchiveFrozen, ArchiveSourcesCleaned); err == nil {
		t.Fatal("skipped task archival")
	}
	if err := NextArchivePhase(ArchiveCompleted, ArchiveFrozen); err == nil {
		t.Fatal("restarted completed archive")
	}
}

type completionStub map[string]bool

func (s completionStub) IsTaskComplete(_ context.Context, id string) (bool, error) { return s[id], nil }
func TestCheckIterationTasksComplete(t *testing.T) {
	ctx := context.Background()
	p := completionStub{"a": true, "b": false}
	if err := CheckIterationTasksComplete(ctx, p, []string{"a", "b"}); err == nil {
		t.Fatal("unfinished task accepted")
	}
	p["b"] = true
	if err := CheckIterationTasksComplete(ctx, p, []string{"a", "b"}); err != nil {
		t.Fatal(err)
	}
	if err := CheckIterationTasksComplete(ctx, p, []string{"a", "a"}); err == nil {
		t.Fatal("duplicate task accepted")
	}
}

func TestArchivePreservesParentRelationship(t *testing.T) {
	archive, err := PrepareIterationArchive(Iteration{ID: "i", Name: "I", State: "active"}, Design{Overview: "design"}, []Task{{ID: "parent"}, {ID: "child", ParentID: "parent"}}, func(Task) bool { return true })
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range archive.Changes {
		if item.TaskID == "child" {
			if item.ParentID != "parent" {
				t.Fatalf("parent missing: %+v", item)
			}
			return
		}
	}
	t.Fatal("child missing")
}
