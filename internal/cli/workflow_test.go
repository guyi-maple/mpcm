package cli

import (
	"bytes"
	"mpcm/internal/core"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWorkflow(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	run := func(input string, args ...string) []byte {
		t.Helper()
		var out, stderr bytes.Buffer
		args = append([]string{"--test-state", path}, args...)
		if code := ExecuteWithService(args, strings.NewReader(input), &out, &stderr, core.Service{}); code != 0 {
			t.Fatalf("%v: %s", args, stderr.String())
		}
		return out.Bytes()
	}
	section := filepath.Join(t.TempDir(), "api.txt")
	if err := os.WriteFile(section, []byte("details"), 0600); err != nil {
		t.Fatal(err)
	}
	run("overall", "design", "put", "--overview", "-", "--section", "api="+section)
	run("implement", "task", "create", "--title", "API", "--description", "-")
	run("", "task", "refs", "1", "--version", "1", "--ref", "api")
	run("", "task", "transition", "1", "--actor", "agent", "--version", "2", "--from", "todo", "--to", "doing")
	result := string(run("", "task", "context", "1"))
	if !strings.Contains(result, "overall") || !strings.Contains(result, "details") {
		t.Fatal(result)
	}
	run("", "task", "transition", "1", "--actor", "agent", "--version", "3", "--from", "doing", "--to", "done")
	if result = string(run("", "task", "get", "1")); !strings.Contains(result, "status: done") {
		t.Fatal(result)
	}
}
