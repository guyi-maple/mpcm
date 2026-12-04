package cli

import (
	"bytes"
	"encoding/json"
	"mpcm/internal/core"
	"mpcm/internal/testprovider"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTaskDescriptionInputs(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("MPCM_CONFIG", filepath.Join(dir, "config.yaml"))
	svc, err := testprovider.New(filepath.Join(dir, "state"))
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "description.txt")
	if err = os.WriteFile(file, []byte("file body"), 0600); err != nil {
		t.Fatal(err)
	}
	run := func(want int, input string, args ...string) string {
		t.Helper()
		var out, errout bytes.Buffer
		code := ExecuteWithService(args, strings.NewReader(input), &out, &errout, svc)
		if code != want {
			t.Fatalf("%v: code %d %s", args, code, errout.String())
		}
		return out.String() + errout.String()
	}
	run(0, "", "iteration", "create", "i", "--name", "Iteration")
	run(0, "", "iteration", "current", "i")
	for _, tc := range []struct {
		args        []string
		input, want string
	}{
		{[]string{"--description", "test-task-desc"}, "", "test-task-desc"},
		{[]string{"--description", file}, "", file},
		{[]string{"--description", "-"}, "", "-"},
		{[]string{"--description-file", file}, "", "file body"},
		{[]string{"--description-file", "-"}, "stdin body", "stdin body"},
	} {
		args := append([]string{"task", "create", "--title", "test"}, tc.args...)
		args = append(args, "--formt-json")
		raw := run(0, tc.input, args...)
		var task core.Task
		if err := json.Unmarshal([]byte(raw), &task); err != nil || task.Description != tc.want {
			t.Fatalf("%v: %q %v", tc.args, raw, err)
		}
	}
	if got := run(1, "", "task", "create", "--title", "invalid", "--description", "text", "--description-file", file); !strings.Contains(got, "cannot be used together") {
		t.Fatal(got)
	}
	if got := run(1, "", "task", "create", "--title", "invalid", "--description-file", filepath.Join(dir, "missing")); !strings.Contains(got, "no such file") {
		t.Fatal(got)
	}
	var tasks []core.Task
	raw := run(0, "", "task", "list", "--formt-json")
	if err := json.Unmarshal([]byte(raw), &tasks); err != nil || len(tasks) != 5 {
		t.Fatalf("unexpected tasks: %q %v", raw, err)
	}
}
func TestTaskDescriptionFlagCompletion(t *testing.T) {
	t.Setenv("MPCM_CONFIG", filepath.Join(t.TempDir(), "missing"))
	for _, tc := range []struct{ flag, want string }{{"--description", ":4"}, {"--description-file", ":0"}} {
		var out, errout bytes.Buffer
		code := ExecuteWithService([]string{"__complete", "task", "create", tc.flag, ""}, strings.NewReader(""), &out, &errout, core.Service{})
		if code != 0 || !strings.Contains(out.String(), tc.want) {
			t.Errorf("%s: %d %q %q", tc.flag, code, out.String(), errout.String())
		}
	}
}
