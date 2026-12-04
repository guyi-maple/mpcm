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
		{[]string{"provider", "task", "--help"}, "project search"},
		{[]string{"provider", "task", "connect", "--help"}, "yaml, ones"},
		{[]string{"__complete", "provider", "task", "connect", ""}, "ones"},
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
		{"provider task status", "mappings"}, {"provider task status list", "status IDs"}, {"provider task status mappings", "mappings"}, {"provider task info", "JSON"}, {"provider coordination info", "JSON"}, {"provider storage info", "JSON"},
		{"provider task project", "search"}, {"provider task project search", "--name"}, {"provider task issue-type", "list"}, {"provider task issue-type list", "--project"},
		{"iteration", "create"}, {"iteration bind", "--provider-iteration"}, {"iteration binding", "remote"}, {"iteration create", "--name"}, {"iteration current", "configuration"}, {"iteration list", "states"}, {"iteration add-task", "TASK"},
		{"iteration archive", "archive"}, {"iteration archive run", "snapshot"}, {"iteration archive show", "JSON"}, {"iteration archive lock", "JSON"}, {"iteration archive recover", "--confirm-reconciled"}, {"iteration archive status", "not_started"}, {"iteration archive check", "complete"},
		{"design", "design"}, {"design get", "overview"}, {"design put", "--section"}, {"task", "lease"}, {"task list", "status"}, {"task get", "ID"}, {"task children", "direct"}, {"task tree", "hierarchy"}, {"task context", "sections"}, {"task create", "--title"}, {"task refs", "--fence"}, {"task transition", "--from"},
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
		{[]string{"__complete", "provider", "task", "connect", ""}, "yaml"},
		{[]string{"__complete", "provider", "task", "connect", "ones", "--"}, "--token-file"},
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
		{"task:\n  name: ones\n", []string{"__complete", "provider", "task", ""}, "project"},
		{"task:\n  name: ones\n", []string{"__complete", "provider", "task", "project", ""}, "search"},
		{"task:\n  name: ones\n", []string{"__complete", "provider", "task", "issue-type", "list", "--"}, "--project"},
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
