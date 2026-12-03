package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestONESProviderDoesNotFallBack(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".mpcm-local"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".mpcm-local", "provider"), []byte("ones.cn"), 0600); err != nil {
		t.Fatal(err)
	}
	var out, diag bytes.Buffer
	out.Reset()
	diag.Reset()
	code := ExecuteWithInput([]string{"--root", root, "--format", "json", "provider", "show"}, strings.NewReader(""), &out, &diag)
	if code != 0 || !strings.Contains(out.String(), `"provider":"ones.cn"`) {
		t.Fatalf("show: %d %s %s", code, out.String(), diag.String())
	}
	out.Reset()
	diag.Reset()
	code = ExecuteWithInput([]string{"--root", root, "task", "list"}, strings.NewReader(""), &out, &diag)
	if code == 0 || !strings.Contains(diag.String(), "refusing to use local task state") {
		t.Fatalf("fallback: %d %s", code, diag.String())
	}
}

func TestONESDesignReadsCurrentWorkspace(t *testing.T) {
	root := t.TempDir()
	for _, dir := range []string{filepath.Join(root, ".mpcm-local"), filepath.Join(root, ".project", "modules", "core")} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, ".mpcm-local", "provider"), []byte("ones.cn"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".project", "modules", "core", "design.md"), []byte("## Design\n<!-- pcm:section=design -->\nbranch content\n"), 0600); err != nil {
		t.Fatal(err)
	}
	var out, diag bytes.Buffer
	code := ExecuteWithInput([]string{"--root", root, "--format", "json", "module", "design", "core", "--full"}, strings.NewReader(""), &out, &diag)
	if code != 0 || !strings.Contains(out.String(), "branch content") {
		t.Fatalf("%d %s %s", code, out.String(), diag.String())
	}
}
