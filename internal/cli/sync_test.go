package cli

import (
	"bytes"
	"context"
	"fmt"
	"mpcm/internal/core"
	"mpcm/internal/filestorage"
	"mpcm/internal/providerconfig"
	"mpcm/internal/testprovider"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type remoteIterationTasks struct {
	tasks          map[string]core.Task
	next, carriers int
	fail           bool
}

func (*remoteIterationTasks) SelfCheck(context.Context) (core.TaskProviderCheck, error) {
	return core.TaskProviderCheck{}, nil
}

func (p *remoteIterationTasks) List(context.Context) ([]core.Task, error) {
	out := []core.Task{}
	for _, v := range p.tasks {
		out = append(out, v)
	}
	return out, nil
}
func (p *remoteIterationTasks) Get(_ context.Context, id string) (core.Task, error) {
	v, ok := p.tasks[id]
	if !ok {
		return core.Task{}, fmt.Errorf("not found %s", id)
	}
	return v, nil
}
func (p *remoteIterationTasks) Create(context.Context, core.Task) (core.Task, error) {
	return core.Task{}, fmt.Errorf("use iteration")
}
func (p *remoteIterationTasks) UpdateStatus(context.Context, core.Transition) (core.Task, error) {
	return core.Task{}, fmt.Errorf("not implemented")
}
func (p *remoteIterationTasks) CreateInIteration(_ context.Context, t core.Task, it core.ProviderIteration) (core.Task, error) {
	if it.ID != "remote-iteration" {
		return core.Task{}, fmt.Errorf("bad iteration")
	}
	p.next++
	t.ID = fmt.Sprintf("task%d", p.next)
	t.Status = "todo"
	t.Version = "1"
	p.tasks[t.ID] = t
	return t, nil
}
func (p *remoteIterationTasks) CreateCarrierRequirement(_ context.Context, it core.ProviderIteration, name string) (string, error) {
	if it.ID != "remote-iteration" || name != "Iteration" {
		return "", fmt.Errorf("bad carrier scope")
	}
	p.carriers++
	return "carrier", nil
}
func (p *remoteIterationTasks) ListInIteration(_ context.Context, it core.ProviderIteration) ([]core.Task, error) {
	if p.fail {
		return nil, fmt.Errorf("remote failed")
	}
	if it.ID != "remote-iteration" {
		return nil, fmt.Errorf("bad iteration")
	}
	return p.List(context.Background())
}
func TestCarrierAndSyncWorkflow(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("MPCM_CONFIG", filepath.Join(dir, "config.yaml"))
	svc, err := testprovider.New(filepath.Join(dir, "state"))
	if err != nil {
		t.Fatal(err)
	}
	remote := &remoteIterationTasks{tasks: map[string]core.Task{}}
	svc.Tasks = remote
	run := func(want int, args ...string) string {
		t.Helper()
		var out, errout bytes.Buffer
		code := ExecuteWithService(args, strings.NewReader(""), &out, &errout, svc)
		if code != want {
			t.Fatalf("%v code=%d out=%s err=%s", args, code, out.String(), errout.String())
		}
		return out.String() + errout.String()
	}
	run(0, "iteration", "create", "i", "--name", "Iteration")
	run(0, "iteration", "current", "i")
	run(0, "iteration", "bind", "i", "--provider-iteration", "remote-iteration")
	run(0, "task", "create", "--title", "one")
	run(0, "task", "create", "--title", "two")
	if remote.carriers != 1 || remote.tasks["task1"].ParentID != "carrier" || remote.tasks["task2"].ParentID != "carrier" {
		t.Fatalf("carrier not reused: %+v", remote)
	}
	run(0, "task", "create", "--title", "child", "--parent", "task1")
	if remote.tasks["task3"].ParentID != "task1" || remote.carriers != 1 {
		t.Fatal("nested parent incorrect")
	}
	remote.tasks["external"] = core.Task{ID: "external", Title: "external task", ParentID: "requirement", Status: "todo", Version: "1"}
	remote.fail = true
	run(1, "task", "sync")
	remote.fail = false
	ids, err := svc.Storage.(filestorage.Provider).ListIterationTasks(context.Background(), "i", svc.TaskNamespace)
	if err != nil || len(ids) != 3 {
		t.Fatalf("unexpected partial sync %v %v", ids, err)
	}
	run(0, "task", "sync")
	run(0, "task", "sync")
	ids, err = svc.Storage.(filestorage.Provider).ListIterationTasks(context.Background(), "i", svc.TaskNamespace)
	if err != nil || len(ids) != 4 {
		t.Fatalf("sync not idempotent %v %v", ids, err)
	}
	if got := run(0, "task", "get", "external"); !strings.Contains(got, "requirement") {
		t.Fatal(got)
	}
}

func TestONESCreateUsesBoundIterationLock(t *testing.T) {
	dir := t.TempDir()
	svc, err := testprovider.New(filepath.Join(dir, "state"))
	if err != nil {
		t.Fatal(err)
	}
	store := svc.Storage.(filestorage.Provider)
	ctx := context.Background()
	if err = store.CreateIteration(ctx, core.Iteration{ID: "local", Name: "I", State: "active"}); err != nil {
		t.Fatal(err)
	}
	namespace := "ones:https://example.invalid/mcp:project"
	if err = store.BindProviderIteration(ctx, "local", namespace, core.ProviderIteration{ID: "remote"}); err != nil {
		t.Fatal(err)
	}
	cfg := providerconfig.Config{Task: providerconfig.Selection{Name: "ones", Settings: map[string]string{"url": "https://example.invalid/mcp", "project": "project", "issue_type": "subtype"}}}
	calls := 0
	fn := func() error { calls++; return core.NotApplied(fmt.Errorf("validation failure")) }
	err = guardONESCreate(ctx, cfg, svc, []string{"task", "create", "--iteration", "remote"}, fn)
	if err == nil || calls != 1 {
		t.Fatalf("%v calls %d", err, calls)
	}
	lock, err := svc.Coordination.Get(ctx, core.IterationLockKey("local"))
	if err != nil || lock.State != "available" {
		t.Fatalf("preflight failure retained lock: %+v %v", lock, err)
	}
	if err = store.AdvanceArchivePhase(ctx, "local", "", core.ArchiveFrozen); err != nil {
		t.Fatal(err)
	}
	err = guardONESCreate(ctx, cfg, svc, []string{"task", "create", "--iteration=remote"}, fn)
	if err == nil || calls != 1 {
		t.Fatalf("frozen create accepted: %v calls %d", err, calls)
	}
}

func TestProviderCreateDispatchReleasesLockOnInvalidInput(t *testing.T) {
	dir := t.TempDir()
	config := filepath.Join(dir, "config.yaml")
	t.Setenv("MPCM_CONFIG", config)
	cfgText := "task:\n  name: ones\n  settings:\n    url: https://example.invalid/mcp\n    project: project\n    issue_type: subtype\n    token_file: /tmp/token\n"
	if err := os.WriteFile(config, []byte(cfgText), 0600); err != nil {
		t.Fatal(err)
	}
	svc, err := testprovider.New(filepath.Join(dir, "state"))
	if err != nil {
		t.Fatal(err)
	}
	store := svc.Storage.(filestorage.Provider)
	ctx := context.Background()
	if err = store.CreateIteration(ctx, core.Iteration{ID: "i", Name: "I", State: "active"}); err != nil {
		t.Fatal(err)
	}
	if err = store.BindProviderIteration(ctx, "i", "ones:https://example.invalid/mcp:project", core.ProviderIteration{ID: "remote"}); err != nil {
		t.Fatal(err)
	}
	var out, errout bytes.Buffer
	code := ExecuteWithService([]string{"provider", "task", "ones", "task", "create", "--iteration", "remote", "--requirement", "req"}, strings.NewReader(""), &out, &errout, svc)
	if code == 0 || !strings.Contains(errout.String(), "--title") {
		t.Fatalf("%d %q", code, errout.String())
	}
	r, err := svc.Coordination.Get(ctx, core.IterationLockKey("i"))
	if err != nil || r.State != "available" {
		t.Fatalf("lock not released: %+v %v", r, err)
	}
}
