package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"mpcm/internal/core"
	"mpcm/internal/testprovider"
)

// 领取任务只依赖本地快照；后端读取失败不能影响领取。
type unavailableReadProvider struct {
	core.TaskProvider
	reads int
}

func (p *unavailableReadProvider) Get(context.Context, string) (core.Task, error) {
	p.reads++
	return core.Task{}, errors.New("backend unavailable")
}
func TestClaimUsesLocalTaskSnapshot(t *testing.T) {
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
	backend := &unavailableReadProvider{TaskProvider: svc.Tasks}
	svc.Tasks = backend
	code, out, errs := run("task", "lease", "claim", "1", "--owner", "agent", "--formt-json")
	var value struct {
		Credential string `json:"credential"`
		Fence      uint64 `json:"fence"`
	}
	if code != 0 || json.Unmarshal([]byte(out), &value) != nil || value.Credential == "" || value.Fence == 0 || backend.reads != 0 {
		t.Fatalf("code=%d out=%q err=%q reads=%d", code, out, errs, backend.reads)
	}
}
