package cli

import (
	"bytes"
	"context"
	"mpcm/internal/core"
	"mpcm/internal/testprovider"
	"path/filepath"
	"strings"
	"testing"
)

type iterationRecordingProvider struct {
	core.TaskProvider
	iteration string
	calls     int
}

func (p *iterationRecordingProvider) CreateInIteration(ctx context.Context, t core.Task, i core.ProviderIteration) (core.Task, error) {
	p.calls++
	p.iteration = i.ID
	return p.TaskProvider.Create(ctx, t)
}
func TestProviderIterationCreationWorkflow(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("MPCM_CONFIG", filepath.Join(dir, "providers.yaml"))
	svc, err := testprovider.New(filepath.Join(dir, "state"))
	if err != nil {
		t.Fatal(err)
	}
	provider := &iterationRecordingProvider{TaskProvider: svc.Tasks}
	svc.Tasks = provider
	run := func(code int, args ...string) string {
		t.Helper()
		var out, errout bytes.Buffer
		got := ExecuteWithService(args, strings.NewReader(""), &out, &errout, svc)
		if got != code {
			t.Fatalf("%v: code %d %s", args, got, errout.String())
		}
		return out.String() + errout.String()
	}
	run(0, "iteration", "create", "i", "--name", "Example")
	run(0, "iteration", "current", "i")
	if got := run(1, "task", "create", "--title", "A"); !strings.Contains(got, "iteration bind") {
		t.Fatal(got)
	}
	if provider.calls != 0 {
		t.Fatal("created without binding")
	}
	run(0, "iteration", "bind", "i", "--provider-iteration", "remote-sprint")
	if got := run(0, "iteration", "binding", "i"); !strings.Contains(got, "remote-sprint") {
		t.Fatal(got)
	}
	run(0, "task", "create", "--title", "A")
	if provider.calls != 1 || provider.iteration != "remote-sprint" {
		t.Fatalf("provider received %+v", provider)
	}
	if got := run(0, "task", "list"); !strings.Contains(got, "A") {
		t.Fatal(got)
	}
}
