package cli

import (
	"bytes"
	"encoding/json"
	"mpcm/internal/core"
	"mpcm/internal/providerconfig"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestJiraWorkflowConfigPersists(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "providers.yaml")
	t.Setenv("MPCM_CONFIG", path)
	if err := os.WriteFile(path, []byte("task:\n  name: jira\n  settings:\n    url: https://example.atlassian.net\n    project: P\n    issue_type: '1'\n"), 0600); err != nil {
		t.Fatal(err)
	}
	var out, errout bytes.Buffer
	code := ExecuteWithService([]string{"provider", "task", "jira", "workflow", "set-status", "--state", "doing", "--id", "3", "--formt-json"}, strings.NewReader(""), &out, &errout, core.Service{})
	if code != 0 || !json.Valid(out.Bytes()) {
		t.Fatalf("%d %s %s", code, out.String(), errout.String())
	}
	cfg, err := providerconfig.Load()
	if err != nil || !strings.Contains(cfg.Task.Settings["status_targets"], `"doing":"3"`) {
		t.Fatalf("%+v %v", cfg, err)
	}
	out.Reset()
	errout.Reset()
	code = ExecuteWithService([]string{"task", "hierarchy-limit", "--formt-json"}, strings.NewReader(""), &out, &errout, core.Service{})
	if code != 0 || !strings.Contains(out.String(), `"maxDepth":1`) {
		t.Fatalf("%d %s %s", code, out.String(), errout.String())
	}
}
