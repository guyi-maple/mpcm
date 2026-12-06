package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"mpcm/internal/core"
	"mpcm/internal/testprovider"
	"path/filepath"
	"strings"
	"testing"
)

type claimStatusProvider struct {
	core.TaskProvider
	before, after error
}

func (p *claimStatusProvider) IsTaskComplete(ctx context.Context, id string) (bool, error) {
	return p.TaskProvider.(core.TaskCompletionProvider).IsTaskComplete(ctx, id)
}

func (*claimStatusProvider) ApproveCarrierRequirement(context.Context, string) error { return nil }
func (*claimStatusProvider) CheckCarrierRequirement(context.Context, string) error   { return nil }
func (p *claimStatusProvider) CheckClaimRequirement(context.Context, string) (string, error) {
	return "req", p.before
}
func (p *claimStatusProvider) AfterClaimRequirement(context.Context, string) error { return p.after }
func TestClaimRequirementFailurePreservesCredential(t *testing.T) {
	for _, tc := range []struct {
		name          string
		before, after error
		credential    bool
	}{{"reject", errors.New("not approved"), nil, false}, {"post claim failure", nil, errors.New("transition uncertain"), true}} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			t.Setenv("MPCM_CONFIG", filepath.Join(dir, "config"))
			svc, err := testprovider.New(filepath.Join(dir, "state"))
			if err != nil {
				t.Fatal(err)
			}
			run := func(args ...string) (int, string, string) {
				var out, errs bytes.Buffer
				code := ExecuteWithService(args, strings.NewReader(""), &out, &errs, svc)
				return code, out.String(), errs.String()
			}
			for _, args := range [][]string{{"iteration", "create", "iter", "--name", "Test"}, {"iteration", "current", "iter"}, {"task", "create", "--title", "test"}} {
				if code, _, e := run(args...); code != 0 {
					t.Fatal(e)
				}
			}
			svc.Tasks = &claimStatusProvider{TaskProvider: svc.Tasks, before: tc.before, after: tc.after}
			code, out, e := run("task", "lease", "claim", "1", "--owner", "agent", "--formt-json")
			if code == 0 {
				t.Fatal("expected failure")
			}
			var value struct {
				Credential string `json:"credential"`
				Fence      uint64 `json:"fence"`
			}
			if tc.credential {
				if err := json.Unmarshal([]byte(out), &value); err != nil || value.Credential == "" || value.Fence == 0 {
					t.Fatalf("missing credential: %q %v stderr %s", out, err, e)
				}
			} else if out != "" {
				t.Fatalf("unexpected credential: %s", out)
			}
			if !strings.Contains(e, "requirement") && tc.credential {
				t.Fatal(e)
			}
		})
	}
}
