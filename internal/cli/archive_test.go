package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"mpcm/internal/core"
	"mpcm/internal/filestorage"
	"mpcm/internal/gitcoordination"
	"mpcm/internal/yamltask"
)

type interruptibleArchiver struct {
	yamltask.Provider
	fail          bool
	calls         int
	beforeArchive func()
}

func (p *interruptibleArchiver) ArchiveTasks(ctx context.Context, iteration string, ids []string) error {
	p.calls++
	if p.beforeArchive != nil {
		p.beforeArchive()
	}
	if p.fail {
		return errors.New("injected archive interruption")
	}
	return p.Provider.ArchiveTasks(ctx, iteration, ids)
}

type interruptibleStorage struct {
	filestorage.Provider
	failCleanup bool
}

func (p *interruptibleStorage) CleanIterationSources(ctx context.Context, id string) error {
	if p.failCleanup {
		return errors.New("injected cleanup interruption")
	}
	return p.Provider.CleanIterationSources(ctx, id)
}

func TestIterationArchiveEndToEnd(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("MPCM_CONFIG", filepath.Join(dir, "config.yaml"))
	svc := testIterationCoordination(t)
	now := time.Now()
	git := svc.Coordination.(gitcoordination.Provider)
	git.Now = func() time.Time { return now }
	svc.Coordination = git
	provider := &interruptibleArchiver{Provider: yamltask.Provider{Path: filepath.Join(dir, "tasks.yaml")}}
	svc.Tasks = provider
	storage := &interruptibleStorage{Provider: filestorage.Provider{Dir: dir}}
	svc.Storage = storage
	svc.TaskNamespace = "test:archive"
	run := func(want int, input string, args ...string) string {
		t.Helper()
		var out, stderr bytes.Buffer
		if got := ExecuteWithService(args, strings.NewReader(input), &out, &stderr, svc); got != want {
			t.Fatalf("%v: exit %d, want %d: %s", args, got, want, stderr.String())
		}
		if want != 0 {
			return stderr.String()
		}
		return out.String()
	}
	run(0, "", "iteration", "create", "i", "--name", "Iteration")
	run(0, "", "iteration", "current", "i")
	section := filepath.Join(dir, "api.txt")
	if err := os.WriteFile(section, []byte("chapter body"), 0600); err != nil {
		t.Fatal(err)
	}
	run(0, "overview", "design", "put", "--overview", "-", "--section", "api="+section)
	run(0, "feature description", "task", "create", "--title", "Feature", "--description-file", "-")
	if got := run(1, "", "iteration", "archive", "i"); !strings.Contains(got, "not complete") {
		t.Fatal(got)
	}
	if got := run(0, "", "iteration", "archive", "status", "i"); strings.TrimSpace(got) != "not_started" {
		t.Fatal(got)
	}
	var lease struct {
		Credential string
		Fence      uint64
	}
	if err := json.Unmarshal([]byte(run(0, "", "task", "lease", "claim", "1", "--owner", "worker", "--formt-json")), &lease); err != nil {
		t.Fatal(err)
	}
	credentials := []string{"--credential", lease.Credential, "--fence", fmt.Sprint(lease.Fence)}
	run(0, "", append([]string{"task", "refs", "1", "--version", "1", "--ref", "api"}, credentials...)...)
	run(0, "", append([]string{"task", "transition", "1", "--actor", "worker", "--version", "1", "--from", "todo", "--to", "doing"}, credentials...)...)
	run(0, "", append([]string{"task", "transition", "1", "--actor", "worker", "--version", "2", "--from", "doing", "--to", "done"}, credentials...)...)

	// Simulate an in-flight write and ensure it cannot race with archival.
	write, err := git.BeginWrite(context.Background(), "1", lease.Credential, lease.Fence)
	if err != nil {
		t.Fatal(err)
	}
	if got := run(1, "", "iteration", "archive", "i"); !strings.Contains(got, "unresolved write") {
		t.Fatal(got)
	}
	if _, err = git.EndWrite(context.Background(), "1", write.OperationID, true); err != nil {
		t.Fatal(err)
	}

	provider.beforeArchive = func() {
		if got := run(1, "blocked", "design", "put", "--overview", "-"); !strings.Contains(got, "lease conflict") {
			t.Fatal(got)
		}
		if got := run(1, "", "task", "create", "--title", "blocked"); !strings.Contains(got, "lease conflict") {
			t.Fatal(got)
		}
	}
	provider.fail = true
	if got := run(1, "", "iteration", "archive", "i"); !strings.Contains(got, "injected archive interruption") {
		t.Fatal(got)
	}
	if got := run(0, "", "iteration", "archive", "status", "i"); strings.TrimSpace(got) != "snapshot_saved" {
		t.Fatal(got)
	}
	if got := run(0, "", "task", "context", "1"); !strings.Contains(got, "chapter body") {
		t.Fatal(got)
	}
	run(1, "blocked", "design", "put", "--overview", "-")
	run(1, "", "task", "create", "--title", "blocked")
	run(1, "", "iteration", "archive", "i")
	var lock core.LeaseRecord
	if err = json.Unmarshal([]byte(run(0, "", "iteration", "archive", "lock", "i", "--formt-json")), &lock); err != nil {
		t.Fatal(err)
	}
	recovery := []string{"iteration", "archive", "recover", "i", "--session", lock.SessionID, "--actor", "operator", "--reason", "fault reconciled", "--confirm-reconciled"}
	run(1, "", recovery...)
	now = now.Add(2 * core.IterationLockTTL)
	run(0, "", recovery...)
	// Durable phase still freezes mutations after the process lock is recovered.
	run(1, "blocked", "design", "put", "--overview", "-")
	provider.fail = false
	storage.failCleanup = true
	if got := run(1, "", "iteration", "archive", "i"); !strings.Contains(got, "injected cleanup interruption") {
		t.Fatal(got)
	}
	if got := run(0, "", "iteration", "archive", "status", "i"); strings.TrimSpace(got) != "tasks_archived" {
		t.Fatal(got)
	}
	if err = json.Unmarshal([]byte(run(0, "", "iteration", "archive", "lock", "i", "--formt-json")), &lock); err != nil {
		t.Fatal(err)
	}
	recovery[5] = lock.SessionID
	now = now.Add(2 * core.IterationLockTTL)
	run(0, "", recovery...)
	storage.failCleanup = false
	run(0, "", "iteration", "archive", "i")
	run(0, "", "iteration", "archive", "i")
	if provider.calls != 2 {
		t.Fatalf("archive provider called %d times", provider.calls)
	}
	if got := run(0, "", "iteration", "archive", "status", "i"); strings.TrimSpace(got) != "completed" {
		t.Fatal(got)
	}
	if got := run(0, "", "iteration", "list"); !strings.Contains(got, "archived") {
		t.Fatal(got)
	}
	snapshot := run(0, "", "iteration", "archive", "show", "i", "--formt-json")
	for _, part := range []string{"overview", "Feature", "feature description", "chapter body"} {
		if !strings.Contains(snapshot, part) {
			t.Fatalf("snapshot missing %s", part)
		}
	}
	for _, name := range []string{"design.yaml", "designrefs.yaml"} {
		matches, err := filepath.Glob(filepath.Join(dir, "iterations", "*", name))
		if err != nil || len(matches) != 0 {
			t.Fatalf("source remained: %v %v", matches, err)
		}
	}
	if all, err := provider.List(context.Background()); err != nil || len(all) != 0 {
		t.Fatalf("archived task visible: %v %v", all, err)
	}
}
