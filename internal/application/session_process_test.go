package application

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"mpcm/internal/repository"
)

// 子进程代表两个独立 CLI session，使用同一个工作区文件锁。
func TestClaimProcessHelper(t *testing.T) {
	root := os.Getenv("MPCM_TEST_ROOT")
	if root == "" {
		return
	}
	_, err := Claim(context.Background(), root, "A", "same-actor", time.Hour)
	if err == nil {
		os.Exit(0)
	}
	if errors.Is(err, ErrNotReady) {
		os.Exit(10)
	}
	os.Exit(11)
}

func TestConcurrentProcessClaims(t *testing.T) {
	root := t.TempDir()
	ctx := context.Background()
	project := []byte("schemaVersion: 1\nid: demo\nname: Demo\nobjective: test\ntechnology: {}\nconstraints: []\niterations:\n  - id: core\n    name: Core\n    dependencies: []\n")
	tasks := []byte("schemaVersion: 1\niterationId: core\ntasks:\n  - id: A\n    title: A\n    description: body\n    designRefs: []\n    acceptanceCriteria: []\n")
	if _, err := Init(ctx, root, project); err != nil {
		t.Fatal(err)
	}
	if err := ImportModule(ctx, root, "core", []byte("## X\n<!-- pcm:section=x -->\n"), tasks); err != nil {
		t.Fatal(err)
	}
	cmds := make([]*exec.Cmd, 2)
	for i := range cmds {
		cmds[i] = exec.Command(os.Args[0], "-test.run=^TestClaimProcessHelper$")
		cmds[i].Env = append(os.Environ(), "MPCM_TEST_ROOT="+root)
		if err := cmds[i].Start(); err != nil {
			t.Fatal(err)
		}
	}
	successes, denied := 0, 0
	for _, cmd := range cmds {
		err := cmd.Wait()
		if err == nil {
			successes++
		} else if e, ok := err.(*exec.ExitError); ok && e.ExitCode() == 10 {
			denied++
		} else {
			t.Fatalf("unexpected process result: %v", err)
		}
	}
	if successes != 1 || denied != 1 {
		t.Fatalf("successful=%d denied=%d", successes, denied)
	}
}

func TestLeaseRecoveryRequiresExpiryAndInvalidatesOldSession(t *testing.T) {
	root := t.TempDir()
	ctx := context.Background()
	project := []byte("schemaVersion: 1\nid: demo\nname: Demo\nobjective: test\ntechnology: {}\nconstraints: []\niterations:\n  - id: core\n    name: Core\n    dependencies: []\n")
	tasks := []byte("schemaVersion: 1\niterationId: core\ntasks:\n  - id: A\n    title: A\n    description: body\n    designRefs: []\n    acceptanceCriteria: []\n")
	if _, err := Init(ctx, root, project); err != nil {
		t.Fatal(err)
	}
	if err := ImportModule(ctx, root, "core", []byte("## X\n<!-- pcm:section=x -->\n"), tasks); err != nil {
		t.Fatal(err)
	}
	first, err := Claim(ctx, root, "A", "actor", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = RecoverTask(ctx, root, "A", "admin", "confirmed stopped"); !errors.Is(err, ErrLeaseConflict) {
		t.Fatalf("active recovery: %v", err)
	}
	task, _, err := repository.ReadTask(root, "core", "A")
	if err != nil {
		t.Fatal(err)
	}
	task.State.LeaseUntil = time.Now().Add(-time.Minute).UTC().Format(time.RFC3339Nano)
	if err = repository.WriteTask(root, task); err != nil {
		t.Fatal(err)
	}
	if _, err = Claim(ctx, root, "A", "actor", time.Hour); !errors.Is(err, ErrNotReady) {
		t.Fatalf("expired claim: %v", err)
	}
	if _, err = Renew(ctx, root, "A", "actor", first.SessionID, first.Version, time.Hour); !errors.Is(err, ErrLeaseConflict) {
		t.Fatalf("expired renewal: %v", err)
	}
	if _, err = RecoverTask(ctx, root, "A", "admin", ""); err == nil {
		t.Fatal("missing reason accepted")
	}
	recovered, err := RecoverTask(ctx, root, "A", "admin", "confirmed stopped")
	if err != nil || recovered.Version != 3 {
		t.Fatalf("recover: %+v %v", recovered, err)
	}
	second, err := Claim(ctx, root, "A", "actor", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if second.SessionID == first.SessionID {
		t.Fatal("session not changed")
	}
	if _, err = UpdateTasks(ctx, root, []UpdateRequest{{ID: "A", Status: "pending", Version: second.Version, Actor: "actor", SessionID: first.SessionID}}); !errors.Is(err, ErrLeaseConflict) {
		t.Fatalf("old session: %v", err)
	}
	b, err := os.ReadFile(filepath.Join(root, ".project", "iterations", "core", "task-A.yaml"))
	if err != nil || !strings.Contains(string(b), second.SessionID) {
		t.Fatalf("session not persisted: %v", err)
	}
}
