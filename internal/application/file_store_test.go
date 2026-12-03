package application

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestFileStorePersistsEachTaskIndependently(t *testing.T) {
	root := t.TempDir()
	project := []byte("schemaVersion: 1\nid: demo\nname: Demo\nobjective: test\ntechnology: {}\nconstraints: []\niterations:\n  - id: core\n    name: Core\n    dependencies: []\n")
	if _, err := Init(context.Background(), root, project); err != nil {
		t.Fatal(err)
	}
	design := []byte("# Core\n\n## Task\n<!-- pcm:section=task -->\nBody\n")
	tasks := []byte("schemaVersion: 1\niterationId: core\ntasks:\n  - id: T-1\n    title: task\n    description: task body\n    designRefs:\n      - iteration: core\n        section: task\n    acceptanceCriteria: []\n")
	if err := ImportModule(context.Background(), root, "core", design, tasks); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, ".project", "iterations", "core", "task-T-1.yaml")
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("independent task YAML was not created: %v", err)
	}
	change, err := Claim(context.Background(), root, "T-1", "agent", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if change.Version != 2 || change.SessionID == "" {
		t.Fatalf("unexpected claim: %#v", change)
	}
	got, err := GetTask(context.Background(), root, "T-1")
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != "running" || got.State.Owner != "agent" {
		t.Fatalf("state was not persisted in task YAML: %#v", got.State)
	}
}

// 批量操作先校验全部版本，后续请求失败不能写入前面的任务。
func TestBulkUpdateValidatesBeforeWriting(t *testing.T) {
	root := t.TempDir()
	ctx := context.Background()
	project := []byte("schemaVersion: 1\nid: demo\nname: Demo\nobjective: test\ntechnology: {}\nconstraints: []\niterations:\n  - id: core\n    name: Core\n    dependencies: []\n")
	if _, err := Init(ctx, root, project); err != nil {
		t.Fatal(err)
	}
	tasks := []byte("schemaVersion: 1\niterationId: core\ntasks:\n  - id: A\n    title: A\n    description: body\n    designRefs: []\n    acceptanceCriteria: []\n  - id: B\n    title: B\n    description: body\n    designRefs: []\n    acceptanceCriteria: []\n")
	if err := ImportModule(ctx, root, "core", []byte("## X\n<!-- pcm:section=x -->\n"), tasks); err != nil {
		t.Fatal(err)
	}
	sessions := map[string]string{}
	for _, id := range []string{"A", "B"} {
		change, err := Claim(ctx, root, id, "agent", time.Hour)
		if err != nil {
			t.Fatal(err)
		}
		sessions[id] = change.SessionID
	}
	_, err := UpdateTasks(ctx, root, []UpdateRequest{{ID: "A", Status: "pending", Version: 2, Actor: "agent", SessionID: sessions["A"]}, {ID: "B", Status: "pending", Version: 1, Actor: "agent", SessionID: sessions["B"]}})
	if err == nil {
		t.Fatal("expected version conflict")
	}
	task, err := GetTask(ctx, root, "A")
	if err != nil || task.Status != "running" || task.Version != 2 {
		t.Fatalf("partial update: %+v %v", task, err)
	}
}

func TestConcurrentClaimsAndSessionOwnership(t *testing.T) {
	root := t.TempDir()
	ctx := context.Background()
	project := []byte("schemaVersion: 1\nid: demo\nname: Demo\nobjective: test\ntechnology: {}\nconstraints: []\niterations:\n  - id: core\n    name: Core\n    dependencies: []\n")
	if _, err := Init(ctx, root, project); err != nil {
		t.Fatal(err)
	}
	tasks := []byte("schemaVersion: 1\niterationId: core\ntasks:\n  - id: A\n    title: A\n    description: body\n    designRefs: []\n    acceptanceCriteria: []\n")
	if err := ImportModule(ctx, root, "core", []byte("## X\n<!-- pcm:section=x -->\n"), tasks); err != nil {
		t.Fatal(err)
	}
	type result struct {
		change TaskChange
		err    error
	}
	results := make(chan result, 2)
	start := make(chan struct{})
	for i := 0; i < 2; i++ {
		go func() { <-start; c, e := Claim(ctx, root, "A", "same-actor", time.Hour); results <- result{c, e} }()
	}
	close(start)
	var winner TaskChange
	successes := 0
	for i := 0; i < 2; i++ {
		r := <-results
		if r.err == nil {
			successes++
			winner = r.change
		} else if !errors.Is(r.err, ErrNotReady) {
			t.Fatal(r.err)
		}
	}
	if successes != 1 || winner.SessionID == "" {
		t.Fatalf("claims: %d %+v", successes, winner)
	}
	if _, err := UpdateTasks(ctx, root, []UpdateRequest{{ID: "A", Status: "pending", Version: 2, Actor: "same-actor", SessionID: "other"}}); !errors.Is(err, ErrLeaseConflict) {
		t.Fatalf("wrong session: %v", err)
	}
	if _, err := Renew(ctx, root, "A", "same-actor", "other", 2, time.Hour); !errors.Is(err, ErrLeaseConflict) {
		t.Fatalf("wrong renew session: %v", err)
	}
	renewed, err := Renew(ctx, root, "A", "same-actor", winner.SessionID, 2, time.Hour)
	if err != nil || renewed.Version != 3 {
		t.Fatalf("renew: %+v %v", renewed, err)
	}
	if _, err = UpdateTasks(ctx, root, []UpdateRequest{{ID: "A", Status: "pending", Version: 3, Actor: "same-actor", SessionID: winner.SessionID}}); err != nil {
		t.Fatal(err)
	}
}
