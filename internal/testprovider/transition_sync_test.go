package testprovider

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"mpcm/internal/core"
)

type failingUpdateProvider struct{ core.TaskProvider }

func (f failingUpdateProvider) UpdateStatus(context.Context, core.Transition) (core.Task, error) {
	return core.Task{}, core.NotApplied(errors.New("remote rejected"))
}

type failingTaskData struct{ core.IterationTaskDataStore }

func (f failingTaskData) PutTaskData(context.Context, string, string, core.Task) error {
	return errors.New("local disk unavailable")
}

func TestRemoteAndLocalTransitionFailures(t *testing.T) {
	for _, tc := range []struct {
		name                  string
		remoteFail, localFail bool
		wantLease             string
	}{
		{"remote failure", true, false, "active"},
		{"local failure after remote success", false, true, "recovery_required"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			svc, err := New(filepath.Join(t.TempDir(), "state"))
			if err != nil {
				t.Fatal(err)
			}
			if err = svc.Storage.(core.IterationStore).CreateIteration(ctx, core.Iteration{ID: "i", Name: "I", State: "active"}); err != nil {
				t.Fatal(err)
			}
			svc.IterationID = "i"
			base := svc.Storage.(core.IterationTaskDataStore)
			svc.TaskData = base
			task, err := svc.Tasks.Create(ctx, core.Task{Type: core.TaskRequirement, Title: "test"})
			if err != nil {
				t.Fatal(err)
			}
			if err = base.PutTaskData(ctx, "i", svc.TaskNamespace, task); err != nil {
				t.Fatal(err)
			}
			if tc.remoteFail {
				svc.Tasks = failingUpdateProvider{svc.Tasks}
			}
			if tc.localFail {
				svc.TaskData = failingTaskData{base}
			}
			lease, err := svc.Coordination.Acquire(ctx, task.ID, "agent", "secret", time.Minute)
			if err != nil {
				t.Fatal(err)
			}
			_, err = svc.Transition(ctx, core.Transition{TaskID: task.ID, ExpectedVersion: task.Version, Actor: "agent", From: core.StatusTodo, To: core.StatusDoing}, "secret", lease.Generation)
			if err == nil {
				t.Fatal("transition unexpectedly succeeded")
			}
			if tc.remoteFail && !errors.Is(err, core.ErrOperationNotApplied) {
				t.Fatalf("expected known remote rejection: %v", err)
			}
			if tc.localFail && !strings.Contains(err.Error(), "updated remotely") {
				t.Fatalf("missing reconciliation guidance: %v", err)
			}
			local, err := base.GetTaskData(ctx, "i", svc.TaskNamespace, task.ID)
			if err != nil || local.Status != core.StatusTodo {
				t.Fatalf("local task=%+v err=%v", local, err)
			}
			rec, err := svc.Coordination.Get(ctx, task.ID)
			if err != nil || rec.State != tc.wantLease {
				t.Fatalf("lease=%+v err=%v", rec, err)
			}
		})
	}
}
