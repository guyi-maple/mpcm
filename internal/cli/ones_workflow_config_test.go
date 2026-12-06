package cli

import (
	"bytes"
	"mpcm/internal/core"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestONESWorkflowCommandsPersist(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "providers.yaml")
	t.Setenv("MPCM_CONFIG", path)
	if err := os.WriteFile(path, []byte("task:\n  name: ones\n  settings:\n    project: project\n    issue_type: subtype\n    url: https://example.test\n    token_file: /tmp/token\n"), 0600); err != nil {
		t.Fatal(err)
	}
	run := func(args ...string) (int, string, string) {
		var out, errs bytes.Buffer
		code := ExecuteWithService(args, strings.NewReader(""), &out, &errs, core.Service{})
		return code, out.String(), errs.String()
	}
	if code, _, e := run("provider", "task", "ones", "workflow", "set-status", "--step", "design", "--name", "设计中"); code != 0 {
		t.Fatal(e)
	}
	if code, o, e := run("provider", "task", "ones", "workflow", "show", "--formt-json"); code != 0 || !strings.Contains(o, "设计中") {
		t.Fatalf("%s %s", o, e)
	}
	if code, _, e := run("provider", "task", "ones", "workflow", "set-route", "--from", "待规划", "--to", "方案评审通过", "--via", "设计中"); code != 0 {
		t.Fatal(e)
	}
	if code, o, e := run("provider", "task", "ones", "workflow", "show"); code != 0 || !strings.Contains(o, "设计中") {
		t.Fatalf("%s %s", o, e)
	}
}
