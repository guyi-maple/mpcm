package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"mpcm/internal/core"
	"mpcm/internal/providerconfig"
)

func TestProviderCommandsKeepWorkflowSelectionInProvider(t *testing.T) {
	path := filepath.Join(t.TempDir(), "providers.yaml")
	t.Setenv("MPCM_CONFIG", path)
	config := "task:\n  name: ones\n  settings:\n    url: https://example.invalid\n    token_file: /tmp/token\n    project: p\n    issue_type: child\n"
	if err := os.WriteFile(path, []byte(config), 0600); err != nil {
		t.Fatal(err)
	}
	run := func(args ...string) (int, string, string) {
		var out, errout bytes.Buffer
		code := ExecuteWithService(args, strings.NewReader(""), &out, &errout, core.Service{})
		return code, out.String(), errout.String()
	}
	code, out, errout := run("provider", "task", "ones", "workflow", "set-transition", "--state", "doing", "--id", "21", "--formt-json")
	if code != 0 || !strings.Contains(out, `"doing":"21"`) {
		t.Fatalf("%d %s %s", code, out, errout)
	}
	cfg, err := providerconfig.Load()
	if err != nil || !strings.Contains(cfg.Task.Settings["workflow_config"], `"doing":"21"`) {
		t.Fatalf("%+v %v", cfg, err)
	}
	code, out, errout = run("task", "transition", "--help")
	if code != 0 || strings.Contains(out, "ones-workflow") {
		t.Fatalf("%d %s %s", code, out, errout)
	}
}
