package cli

import (
	"bytes"
	"mpcm/internal/core"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestHelpAndProviderCompletionWithoutConfiguration(t *testing.T) {
	t.Setenv("MPCM_CONFIG", t.TempDir()+"/missing.yaml")
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"provider", "task", "--help"}, "provider-specific"},
		{[]string{"provider", "task", "--help"}, "Default: yaml"},
		{[]string{"provider", "task", "connect", "--help"}, "yaml, ones"},
		{[]string{"__complete", "provider", "task", "connect", ""}, "ones"},
		{[]string{"__complete", "provider", "task", "connect", ""}, "yaml"},
		{[]string{"__complete", "provider", "task", "connect", "yaml", "--pa"}, "--path"},
		{[]string{"__complete", "provider", "coordination", "connect", "git", "--"}, "--path"},
		{[]string{"iteration", "--help"}, "Create an iteration"},
	} {
		var out, errout bytes.Buffer
		if code := ExecuteWithService(tc.args, strings.NewReader(""), &out, &errout, core.Service{}); code != 0 || !strings.Contains(out.String(), tc.want) {
			t.Errorf("%v: code=%d stdout=%q stderr=%q", tc.args, code, out.String(), errout.String())
		}
	}
}

func TestEveryCommandHelpWithoutProviders(t *testing.T) {
	config := t.TempDir() + "/missing.yaml"
	t.Setenv("MPCM_CONFIG", config)
	cases := []struct{ command, want string }{
		{"", "completion"}, {"version", "version"}, {"provider", "provider"},
		{"provider task", "yaml"}, {"provider coordination", "git"}, {"provider storage", "file"},
		{"provider task connect", "ones"}, {"provider coordination connect", "git"}, {"provider storage connect", "file"},
		{"provider task connect yaml", "--path"}, {"provider task connect ones", "--token-file"}, {"provider coordination connect git", "--path"}, {"provider storage connect file", "--path"},
		{"provider task ones requirement", "list"}, {"provider task ones requirement list", "--iteration"}, {"provider task ones iteration", "search"}, {"provider task ones iteration list", "--formt-json"}, {"provider task ones iteration search", "--name"}, {"provider task ones status", "mappings"}, {"provider task ones status list", "status IDs"}, {"provider task ones status mappings", "mappings"}, {"provider task info", "JSON"}, {"provider coordination info", "JSON"}, {"provider storage info", "JSON"},
		{"provider task ones project", "search"}, {"provider task ones project search", "--name"}, {"provider task ones issue-type", "list"}, {"provider task ones issue-type list", "--project"},
		{"provider task check", "read-only"}, {"provider task ones check", "--requirement"}, {"provider task ones workflow", "set-route"}, {"provider task ones workflow show", "steps"}, {"provider task ones workflow set-status", "--step"}, {"provider task ones workflow set-route", "--via"},
		{"iteration", "create"}, {"iteration bind", "--provider-iteration"}, {"iteration binding", "remote"}, {"iteration create", "--name"}, {"iteration current", "configuration"}, {"iteration list", "states"}, {"iteration add-task", "TASK"},
		{"iteration archive", "archive"}, {"iteration archive run", "snapshot"}, {"iteration archive show", "JSON"}, {"iteration archive lock", "JSON"}, {"iteration archive recover", "--confirm-reconciled"}, {"iteration archive status", "not_started"}, {"iteration archive check", "complete"},
		{"design", "design"}, {"design get", "overview"}, {"design put", "--section"}, {"task", "lease"}, {"task list", "status"}, {"task sync", "iteration"}, {"task get", "ID"}, {"task children", "direct"}, {"task tree", "hierarchy"}, {"task context", "sections"}, {"task create", "--title"}, {"task refs", "--fence"}, {"task transition", "--from"},
		{"task cascade", "--actor"},
		{"task lease", "credential"}, {"task lease get", "JSON"}, {"task lease claim", "--owner"}, {"task lease renew", "--ttl"}, {"task lease release", "--fence"}, {"task lease recover", "--confirm-stopped"}, {"task lease finish-recovery", "--confirm-reconciled"},
	}
	for _, tc := range cases {
		t.Run(tc.command, func(t *testing.T) {
			var out, errout bytes.Buffer
			args := append(strings.Fields(tc.command), "--help")
			code := ExecuteWithService(args, strings.NewReader(""), &out, &errout, core.Service{})
			if code != 0 || !strings.Contains(out.String(), tc.want) {
				t.Fatalf("code=%d output=%q errors=%q", code, out.String(), errout.String())
			}
		})
	}
	if _, err := os.Stat(config); !os.IsNotExist(err) {
		t.Fatalf("help modified configuration: %v", err)
	}
}

func TestCompletionWithoutSideEffects(t *testing.T) {
	dir := t.TempDir()
	config := filepath.Join(dir, "missing.yaml")
	t.Setenv("MPCM_CONFIG", config)
	file := filepath.Join(dir, "overview.txt")
	if err := os.WriteFile(file, []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		args []string
		want string
	}{
		{[]string{"__complete", ""}, "iteration"},
		{[]string{"__complete", "task", "lease", ""}, "claim"},
		{[]string{"__complete", "task", "transition", "--"}, "--credential"},
		{[]string{"__complete", "task", ""}, "cascade"},
		{[]string{"__complete", "task", "cascade", "--"}, "--actor"},
		{[]string{"__complete", "provider", "task", "connect", ""}, "yaml"},
		{[]string{"__complete", "provider", "task", "connect", "ones", "--"}, "--token-file"},
		{[]string{"__complete", "provider", "task", "connect", "ones", "--project-n"}, "--project-name"},
		{[]string{"__complete", "provider", "task", "connect", "ones", "--issue-type-n"}, "--issue-type-name"},
		{[]string{"__complete", "provider", "storage", "connect", "file", "--path", ""}, ":0"},
		{[]string{"__complete", "design", "put", "--section", "api=" + filepath.Join(dir, "over")}, "api=" + file},
		{[]string{"__complete", "task", "get", ""}, ":4"},
	}
	for _, tc := range cases {
		var out, errout bytes.Buffer
		code := ExecuteWithService(tc.args, strings.NewReader(""), &out, &errout, core.Service{})
		if code != 0 || !strings.Contains(out.String(), tc.want) {
			t.Errorf("%v: code=%d output=%q errors=%q", tc.args, code, out.String(), errout.String())
		}
	}
	if _, err := os.Stat(config); !os.IsNotExist(err) {
		t.Fatalf("completion modified configuration: %v", err)
	}
}

func TestConfiguredProviderCompletion(t *testing.T) {
	config := filepath.Join(t.TempDir(), "providers.yaml")
	t.Setenv("MPCM_CONFIG", config)
	for _, tc := range []struct {
		config string
		args   []string
		want   string
	}{
		{"task:\n  name: ones\n", []string{"__complete", "provider", "task", "ones", ""}, "project"},
		{"task:\n  name: ones\n", []string{"__complete", "provider", "task", "ones", ""}, "iteration"},
		{"task:\n  name: ones\n", []string{"__complete", "provider", "task", "ones", "iteration", ""}, "search"},
		{"task:\n  name: ones\n", []string{"__complete", "provider", "task", "ones", "workflow", ""}, "set-route"},
		{"task:\n  name: ones\n", []string{"__complete", "provider", "task", "ones", "workflow", "set-route", "--"}, "--via"},
		{"task:\n  name: ones\n", []string{"__complete", "provider", "task", "ones", "workflow", "set-status", "--step", ""}, "approved"},
		{"task:\n  name: ones\n", []string{"__complete", "provider", "task", "ones", "check", "--"}, "--requirement"},
		{"task:\n  name: ones\n", []string{"__complete", "provider", "task", "ones", "iteration", "search", "--"}, "--name"},
		{"task:\n  name: ones\n", []string{"__complete", "provider", "task", "ones", "requirement", ""}, "list"},
		{"task:\n  name: ones\n", []string{"__complete", "provider", "task", "ones", "workflow", "set-status", "--step", ""}, "development_done"},
		{"task:\n  name: ones\n", []string{"__complete", "provider", "task", "ones", "iteration", "list", "--"}, "--formt-json"},
		{"task:\n  name: ones\n", []string{"__complete", "provider", "task", "ones", "project", ""}, "search"},
		{"task:\n  name: ones\n", []string{"__complete", "provider", "task", "ones", "issue-type", "list", "--"}, "--project"},
		{"task:\n  name: yaml\n", []string{"__complete", "task", "transition", "--from", ""}, "todo"},
	} {
		if err := os.WriteFile(config, []byte(tc.config), 0600); err != nil {
			t.Fatal(err)
		}
		var out, errout bytes.Buffer
		code := ExecuteWithService(tc.args, strings.NewReader(""), &out, &errout, core.Service{})
		if code != 0 || !strings.Contains(out.String(), tc.want) {
			t.Errorf("%v: code=%d output=%q errors=%q", tc.args, code, out.String(), errout.String())
		}
		got, err := os.ReadFile(config)
		if err != nil || string(got) != tc.config {
			t.Errorf("completion changed configuration: %q %v", got, err)
		}
	}
}

func TestProviderConnectHelpLayout(t *testing.T) {
	config := filepath.Join(t.TempDir(), "providers.yaml")
	t.Setenv("MPCM_CONFIG", config)
	cases := []struct {
		args []string
		want []string
	}{
		{[]string{"provider", "task", "connect", "ones", "--help"}, []string{"Usage:\n  mpcm provider task connect ones [options]", "Options:\n", "--project ID", "--project-name NAME", "--issue-type ID", "--issue-type-name NAME", "--token-file FILE", "--url URL", "--status-map ID=STATE", "-h, --help", "(required)", "(default: https://mcp.ones.cn/mcp)", "Status mapping:", "Configuration:", "Examples:"}},
		{[]string{"provider", "task", "connect", "ones", "--project", "some-id", "-h"}, []string{"Options:", "--status-map ID=STATE", "Examples:"}},
		{[]string{"provider", "task", "connect", "ones", "--help", "--project", "some-id"}, []string{"Options:", "--project ID", "Examples:"}},
		{[]string{"provider", "task", "connect", "yaml", "--help"}, []string{"Usage:", "Options:", "--path FILE", "Examples:"}},
		{[]string{"provider", "coordination", "connect", "git", "--help"}, []string{"Usage:", "Options:", "--path REPO", "Examples:"}},
		{[]string{"provider", "storage", "connect", "file", "--help"}, []string{"Usage:", "Options:", "--path DIR", "Examples:"}},
	}
	for _, tc := range cases {
		t.Run(strings.Join(tc.args, " "), func(t *testing.T) {
			var out, errout bytes.Buffer
			code := ExecuteWithService(tc.args, strings.NewReader(""), &out, &errout, core.Service{})
			if code != 0 {
				t.Fatalf("code %d: %s", code, errout.String())
			}
			for _, w := range tc.want {
				if !strings.Contains(out.String(), w) {
					t.Errorf("missing %q in %q", w, out.String())
				}
			}
		})
	}
	if _, err := os.Stat(config); !os.IsNotExist(err) {
		t.Fatalf("help modified configuration: %v", err)
	}
}

func TestFailedNameConnectPreservesExistingConfig(t *testing.T) {
	dir := t.TempDir()
	config := filepath.Join(dir, "providers.yaml")
	t.Setenv("MPCM_CONFIG", config)
	original := []byte("task:\n  name: yaml\n  path: /tmp/existing-tasks.yaml\n")
	if err := os.WriteFile(config, original, 0600); err != nil {
		t.Fatal(err)
	}
	var out, errout bytes.Buffer
	code := ExecuteWithService([]string{"provider", "task", "connect", "ones", "--project", "p", "--project-name", "MPCM", "--issue-type-name", "需求", "--token-file", "missing"}, strings.NewReader(""), &out, &errout, core.Service{})
	if code == 0 || !strings.Contains(errout.String(), "exactly one") {
		t.Fatalf("code=%d stderr=%s", code, errout.String())
	}
	got, err := os.ReadFile(config)
	if err != nil || !bytes.Equal(got, original) {
		t.Fatalf("configuration changed: %q %v", got, err)
	}
}

func TestONESNamespaceRequiresMatchingProvider(t *testing.T) {
	config := filepath.Join(t.TempDir(), "providers.yaml")
	t.Setenv("MPCM_CONFIG", config)
	run := func(args ...string) (int, string, string) {
		t.Helper()
		var out, errout bytes.Buffer
		code := ExecuteWithService(args, strings.NewReader(""), &out, &errout, core.Service{})
		return code, out.String(), errout.String()
	}
	if code, out, errout := run("provider", "task", "ones", "--help"); code != 0 || !strings.Contains(out, "iteration search") {
		t.Fatalf("unconfigured help %d %q %q", code, out, errout)
	}
	if code, _, errout := run("provider", "task", "ones", "iteration", "list"); code == 0 || !strings.Contains(errout, "not connected") {
		t.Fatalf("unconfigured command: %d %q", code, errout)
	}
	if err := os.WriteFile(config, []byte("task:\n  name: yaml\n  path: /tmp/yaml-tasks\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if code, _, errout := run("provider", "task", "ones", "info"); code == 0 || !strings.Contains(errout, "current: \"yaml\"") {
		t.Fatalf("wrong provider: %d %q", code, errout)
	}
	if code, _, errout := run("provider", "task", "iteration", "list"); code == 0 || !strings.Contains(errout, "unknown task provider command") {
		t.Fatalf("unqualified command accepted: %d %q", code, errout)
	}
	if code, out, errout := run("__complete", "provider", "task", ""); code != 0 || !strings.Contains(out, "ones") || strings.Contains(out, "\niteration\n") {
		t.Fatalf("top-level completion: %d %q %q", code, out, errout)
	}
}

func TestJiraProviderHelpAndCompletion(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"provider", "task", "connect", "jira", "--help"}, "--subtask-type"},
		{[]string{"__complete", "provider", "task", "connect", ""}, "jira"},
		{[]string{"__complete", "provider", "task", "connect", "jira", "--"}, "--token-file"},
	} {
		var out, errout bytes.Buffer
		code := ExecuteWithService(tc.args, strings.NewReader(""), &out, &errout, core.Service{})
		if code != 0 || !strings.Contains(out.String(), tc.want) {
			t.Fatalf("%v: code=%d out=%q err=%q", tc.args, code, out.String(), errout.String())
		}
	}
}

func TestJiraDiscoveryHelpAndCompletion(t *testing.T) {
	t.Setenv("MPCM_CONFIG", t.TempDir()+"/missing.yaml")
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"provider", "task", "jira", "--help"}, "project list"},
		{[]string{"provider", "task", "jira", "project", "list", "--help"}, "--token-file"},
		{[]string{"provider", "task", "jira", "issue-type", "list", "--help"}, "--project"},
		{[]string{"__complete", "provider", "task", ""}, "jira"},
		{[]string{"__complete", "provider", "task", "jira", ""}, "issue-type"},
		{[]string{"__complete", "provider", "task", "jira", "project", "list", "--"}, "--token-file"},
		{[]string{"__complete", "provider", "task", "jira", "project", "list", "--token-file", ""}, ":0"},
		{[]string{"__complete", "provider", "task", "jira", "issue-type", "list", "--"}, "--project"},
	} {
		var out, errout bytes.Buffer
		code := ExecuteWithService(tc.args, strings.NewReader(""), &out, &errout, core.Service{})
		if code != 0 || !strings.Contains(out.String(), tc.want) {
			t.Errorf("%v: %d %q %q", tc.args, code, out.String(), errout.String())
		}
	}
}

func TestJiraWorkflowHelpAndCompletion(t *testing.T) {
	t.Setenv("MPCM_CONFIG", t.TempDir()+"/missing")
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"provider", "task", "jira", "--help"}, "workflow"},
		{[]string{"provider", "task", "jira", "workflow", "set-status", "--help"}, "--state"},
		{[]string{"__complete", "provider", "task", "jira", ""}, "workflow"},
		{[]string{"__complete", "provider", "task", "jira", "workflow", ""}, "set-status"},
		{[]string{"__complete", "provider", "task", "jira", "workflow", "set-status", "--"}, "--id"},
		{[]string{"task", "hierarchy-limit", "--help"}, "depth"},
	} {
		var out, errout bytes.Buffer
		code := ExecuteWithService(tc.args, strings.NewReader(""), &out, &errout, core.Service{})
		if code != 0 || !strings.Contains(out.String(), tc.want) {
			t.Errorf("%v: %d %q %q", tc.args, code, out.String(), errout.String())
		}
	}
}

func TestJiraStatusHelpAndCompletion(t *testing.T) {
	t.Setenv("MPCM_CONFIG", t.TempDir()+"/missing")
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"provider", "task", "jira", "--help"}, "status list"},
		{[]string{"provider", "task", "jira", "status", "--help"}, "--issue-type"},
		{[]string{"provider", "task", "jira", "status", "list", "--help"}, "--formt-json"},
		{[]string{"__complete", "provider", "task", "jira", ""}, "status"},
		{[]string{"__complete", "provider", "task", "jira", "status", ""}, "list"},
		{[]string{"__complete", "provider", "task", "jira", "status", "list", "--"}, "--issue-type"},
	} {
		var out, errout bytes.Buffer
		code := ExecuteWithService(tc.args, strings.NewReader(""), &out, &errout, core.Service{})
		if code != 0 || !strings.Contains(out.String(), tc.want) {
			t.Errorf("%v: %d %q %q", tc.args, code, out.String(), errout.String())
		}
	}
	var out, errout bytes.Buffer
	code := ExecuteWithService([]string{"provider", "task", "jira", "status", "list"}, strings.NewReader(""), &out, &errout, core.Service{})
	if code == 0 || !strings.Contains(errout.String(), "not connected") {
		t.Fatalf("%d %q", code, errout.String())
	}
}
