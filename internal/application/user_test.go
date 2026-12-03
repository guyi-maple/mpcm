package application

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"mpcm/internal/repository"
)

func TestAssignedClaim(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	project := []byte("schemaVersion: 1\nid: demo\nname: Demo\nobjective: test\ntechnology: {}\nconstraints: []\niterations:\n  - id: core\n    name: Core\n    dependencies: []\n")
	design := []byte("## Design\n<!-- pcm:section=design -->\ntext\n")
	tasks := []byte("schemaVersion: 1\niterationId: core\ntasks:\n  - id: A\n    title: A\n    description: body\n    assignee: alice\n    designRefs: []\n    acceptanceCriteria: []\n  - id: B\n    title: B\n    description: body\n    designRefs: []\n    acceptanceCriteria: []\n")
	if _, err := Init(ctx, root, project); err != nil {
		t.Fatal(err)
	}
	if err := ImportModule(ctx, root, "core", design, tasks); err != nil {
		t.Fatal(err)
	}
	if _, err := Claim(ctx, root, "A", "agent", time.Minute); err == nil {
		t.Fatal("missing user accepted")
	}
	if _, err := Claim(ctx, root, "B", "agent", time.Minute); err != nil {
		t.Fatalf("unassigned claim: %v", err)
	}
	if err := SetCurrentUser(ctx, root, "bob"); err != nil {
		t.Fatal(err)
	}
	if _, err := Claim(ctx, root, "A", "agent", time.Minute); err == nil || !strings.Contains(err.Error(), "assigned") {
		t.Fatalf("mismatch: %v", err)
	}
	task, _, err := repository.ReadTask(root, "core", "A")
	if err != nil || task.State.Status != "pending" || task.State.Version != 1 {
		t.Fatalf("rejected claim changed task: %+v %v", task, err)
	}
	if err := SetCurrentUser(ctx, root, "alice"); err != nil {
		t.Fatal(err)
	}
	u, err := GetCurrentUser(ctx, root)
	if err != nil || u.ID != "alice" {
		t.Fatalf("user: %+v %v", u, err)
	}
	if _, err := Claim(ctx, root, "A", "agent", time.Minute); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, ".project", "locks", "current-user.json")); err != nil {
		t.Fatal(err)
	}
}

func TestAssignTask(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	project := []byte("schemaVersion: 1\nid: demo\nname: Demo\nobjective: test\ntechnology: {}\nconstraints: []\niterations:\n  - id: core\n    name: Core\n    dependencies: []\n")
	tasks := []byte("schemaVersion: 1\niterationId: core\ntasks:\n  - id: A\n    title: A\n    description: body\n    designRefs: []\n    acceptanceCriteria: []\n")
	if _, err := Init(ctx, root, project); err != nil {
		t.Fatal(err)
	}
	if err := ImportModule(ctx, root, "core", []byte("## D\n<!-- pcm:section=d -->\n"), tasks); err != nil {
		t.Fatal(err)
	}
	if err := AssignTask(ctx, root, "A", "alice"); err != nil {
		t.Fatal(err)
	}
	if _, err := Claim(ctx, root, "A", "agent", time.Minute); err == nil {
		t.Fatal("assigned task accepted without user")
	}
	if err := AssignTask(ctx, root, "A", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := Claim(ctx, root, "A", "agent", time.Minute); err != nil {
		t.Fatal(err)
	}
	if err := AssignTask(ctx, root, "A", "alice"); err == nil {
		t.Fatal("running task reassigned")
	}
}
