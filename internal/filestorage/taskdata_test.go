package filestorage

import (
	"context"
	"path/filepath"
	"testing"

	"mpcm/internal/core"
)

func TestTaskDataPersistsWithMembership(t *testing.T) {
	ctx := context.Background()
	p := Provider{Dir: filepath.Join(t.TempDir(), "store")}
	for _, id := range []string{"one", "two"} {
		if err := p.CreateIteration(ctx, core.Iteration{ID: id, Name: id, State: "active"}); err != nil {
			t.Fatal(err)
		}
	}
	task := core.Task{ID: "A-1", Type: core.TaskRequirement, Title: "A", Status: core.StatusTodo, Version: "1"}
	if err := p.PutTaskData(ctx, "one", "remote", task); err != nil {
		t.Fatal(err)
	}
	ids, err := p.ListIterationTasks(ctx, "one", "remote")
	if err != nil || len(ids) != 1 || ids[0] != task.ID {
		t.Fatalf("ids=%v err=%v", ids, err)
	}
	task.Status = core.StatusDoing
	task.Version = "2"
	if err = p.PutTaskData(ctx, "one", "remote", task); err != nil {
		t.Fatal(err)
	}
	reopened := Provider{Dir: p.Dir}
	got, err := reopened.GetTaskData(ctx, "one", "remote", task.ID)
	if err != nil || got.Status != core.StatusDoing || got.Version != "2" || got.Type != core.TaskRequirement {
		t.Fatalf("task=%+v err=%v", got, err)
	}
	if err = p.PutTaskData(ctx, "two", "remote", task); err == nil {
		t.Fatal("cross-iteration reassignment accepted")
	}
	got, err = p.GetTaskData(ctx, "one", "remote", task.ID)
	if err != nil || got.Version != "2" {
		t.Fatalf("existing snapshot changed: %+v %v", got, err)
	}
	task.Type = core.TaskSubtask
	task.ParentID = ""
	if err = p.PutTaskData(ctx, "one", "remote", task); err == nil {
		t.Fatal("orphan subtask accepted")
	}
}
