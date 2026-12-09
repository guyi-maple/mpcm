package testprovider

import (
	"context"
	"mpcm/internal/core"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func TestConcurrentClaim(t *testing.T) {
	ctx := context.Background()
	s, err := New(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Storage.(core.IterationStore).CreateIteration(ctx, core.Iteration{ID: "i", Name: "I", State: "active"}); err != nil {
		t.Fatal(err)
	}
	s.IterationID = "i"
	s.TaskData = s.Storage.(core.IterationTaskDataStore)
	task, err := s.Create(ctx, core.Task{Type: core.TaskRequirement, Title: "task"})
	if err != nil {
		t.Fatal(err)
	}
	if err = s.TaskData.PutTaskData(ctx, "i", s.TaskNamespace, task); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	results := make(chan error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			lease, e := s.Coordination.Acquire(ctx, task.ID, "agent", "secret", time.Minute)
			if e == nil {
				_, e = s.Transition(ctx, core.Transition{TaskID: task.ID, ExpectedVersion: task.Version, Actor: "agent", From: "todo", To: "doing"}, "secret", lease.Generation)
			}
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
