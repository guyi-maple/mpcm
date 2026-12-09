package yamltask

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"mpcm/internal/core"
)

func TestTaskLifecycle(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "tasks.yaml")
	p := Provider{Path: path}
	v, err := p.Create(ctx, core.Task{Title: "API", Description: "details"})
	if err != nil {
		t.Fatal(err)
	}
	if v.ID != "1" || v.Status != "todo" || v.Version != "1" {
		t.Fatalf("%+v", v)
	}
	v, err = p.UpdateStatus(ctx, core.Transition{TaskID: v.ID, ExpectedVersion: v.Version, From: "todo", To: "doing"})
	if err != nil {
		t.Fatal(err)
	}
	if v.Version != "2" || v.Status != "doing" {
		t.Fatalf("%+v", v)
	}
	found, err := (Provider{Path: path}).Get(ctx, v.ID)
	if err != nil || found.Description != "details" {
		t.Fatalf("%+v %v", found, err)
	}
}
func TestConcurrentCreate(t *testing.T) {
	p := Provider{Path: filepath.Join(t.TempDir(), "tasks.yaml")}
	var wg sync.WaitGroup
	errs := make(chan error, 12)
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := p.Create(context.Background(), core.Task{Title: "task"})
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	list, err := p.List(context.Background())
	if err != nil || len(list) != 12 {
		t.Fatalf("%d %v", len(list), err)
	}
}
func TestMalformedFileIsNotOverwritten(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tasks.yaml")
	data := []byte("unknown_field: true\n")
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	p := Provider{Path: path}
	if _, err := p.Create(context.Background(), core.Task{Title: "x"}); err == nil {
		t.Fatal("accepted unknown field")
	}
	after, err := os.ReadFile(path)
	if err != nil || string(after) != string(data) {
		t.Fatalf("file changed: %q %v", after, err)
	}
}

func TestArchiveTasksRequiresCompletionAndIsIdempotent(t *testing.T) {
	ctx := context.Background()
	p := Provider{Path: filepath.Join(t.TempDir(), "tasks.yaml")}
	v, err := p.Create(ctx, core.Task{Title: "task"})
	if err != nil {
		t.Fatal(err)
	}
	if err = p.ArchiveTasks(ctx, "i", []string{v.ID}); err == nil {
		t.Fatal("unfinished task archived")
	}
	v, err = p.UpdateStatus(ctx, core.Transition{TaskID: v.ID, ExpectedVersion: v.Version, From: "todo", To: "doing"})
	if err != nil {
		t.Fatal(err)
	}
	v, err = p.UpdateStatus(ctx, core.Transition{TaskID: v.ID, ExpectedVersion: v.Version, From: "doing", To: "done"})
	if err != nil {
		t.Fatal(err)
	}
	if err = p.ArchiveTasks(ctx, "i", []string{v.ID}); err != nil {
		t.Fatal(err)
	}
	if err = p.ArchiveTasks(ctx, "i", []string{v.ID}); err != nil {
		t.Fatal(err)
	}
	tasks, err := p.List(ctx)
	if err != nil || len(tasks) != 0 {
		t.Fatalf("%v %v", tasks, err)
	}
	if err = p.ArchiveTasks(ctx, "other", []string{v.ID}); err == nil {
		t.Fatal("reassignment accepted")
	}
}

func TestParentValidationAndPersistence(t *testing.T) {
	p := Provider{Path: filepath.Join(t.TempDir(), "tasks.yaml")}
	ctx := context.Background()
	if _, err := p.Create(ctx, core.Task{Title: "missing", ParentID: "missing"}); err == nil {
		t.Fatal("missing parent accepted")
	}
	parent, err := p.Create(ctx, core.Task{Type: core.TaskRequirement, Title: "parent"})
	if err != nil {
		t.Fatal(err)
	}
	child, err := p.Create(ctx, core.Task{Type: core.TaskSubtask, Title: "child", ParentID: parent.ID})
	if err != nil {
		t.Fatal(err)
	}
	got, err := p.Get(ctx, child.ID)
	if err != nil || got.ParentID != parent.ID {
		t.Fatalf("%+v %v", got, err)
	}
}
