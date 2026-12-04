package testprovider

import (
	"context"
	"mpcm/internal/core"
	"path/filepath"
	"sync"
	"testing"
)

func TestConcurrentClaim(t *testing.T) {
	ctx := context.Background()
	s := New(filepath.Join(t.TempDir(), "state.json"))
	task, err := s.Create(ctx, core.Task{Title: "task"})
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	results := make(chan error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, e := s.Transition(ctx, core.Transition{TaskID: task.ID, ExpectedVersion: task.Version, Actor: "agent", From: "todo", To: "doing"})
			results <- e
		}()
	}
	wg.Wait()
	close(results)
	success := 0
	for e := range results {
		if e == nil {
			success++
		}
	}
	if success != 1 {
		t.Fatalf("expected one successful claim, got %d", success)
	}
	got, err := s.Get(ctx, task.ID)
	if err != nil || got.Status != "doing" || got.Version != "2" {
		t.Fatalf("unexpected task %#v: %v", got, err)
	}
}

func TestTransactionRollback(t *testing.T) {
	ctx := context.Background()
	s := New(filepath.Join(t.TempDir(), "state.json"))
	task, err := s.Create(ctx, core.Task{Title: "task"})
	if err != nil {
		t.Fatal(err)
	}
	tx, err := s.Atomic.Begin(ctx, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.Tasks.UpdateStatus(ctx, tx, core.Transition{TaskID: task.ID, ExpectedVersion: "1", From: "todo", To: "doing"})
	if err != nil {
		t.Fatal(err)
	}
	if err = tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	got, err := s.Get(ctx, task.ID)
	if err != nil || got.Status != "todo" || got.Version != "1" {
		t.Fatalf("rollback failed: %#v %v", got, err)
	}
}
