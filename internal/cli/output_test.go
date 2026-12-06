package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"mpcm/internal/core"
	"mpcm/internal/testprovider"
)

func TestUnifiedOutputFormats(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("MPCM_CONFIG", filepath.Join(dir, "config.yaml"))
	svc, err := testprovider.New(filepath.Join(dir, "state"))
	if err != nil {
		t.Fatal(err)
	}
	run := func(input string, args ...string) string {
		t.Helper()
		var out, errout bytes.Buffer
		code := ExecuteWithService(args, strings.NewReader(input), &out, &errout, svc)
		if code != 0 {
			t.Fatalf("%v: %s", args, errout.String())
		}
		return out.String()
	}
	check := func(args ...string) {
		t.Helper()
		plain := run("", args...)
		if json.Valid([]byte(plain)) {
			t.Fatalf("unexpected JSON for %v: %s", args, plain)
		}
		jsonArgs := append(append([]string{}, args...), "--formt-json")
		raw := run("", jsonArgs...)
		if !json.Valid([]byte(raw)) {
			t.Fatalf("invalid JSON for %v: %s", jsonArgs, raw)
		}
	}
	run("", "iteration", "create", "i", "--name", "I")
	run("", "iteration", "current", "i")
	run("overview", "design", "put", "--overview", "-")
	run("", "task", "create", "--title", "root")
	run("", "task", "create", "--title", "child", "--parent", "1")
	for _, args := range [][]string{{"version"}, {"iteration", "list"}, {"iteration", "archive", "status", "i"}, {"design", "get"}, {"task", "list"}, {"task", "get", "1"}, {"task", "context", "1"}, {"task", "children", "1"}, {"task", "tree"}, {"task", "lease", "get", "1"}} {
		check(args...)
	}
	// 成功操作也应返回可解析的 JSON。
	raw := run("", "iteration", "create", "j", "--name", "J", "--formt-json")
	if !json.Valid([]byte(raw)) {
		t.Fatal(raw)
	}
}
func TestProviderOutputFormatsAndInteractiveGuard(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("MPCM_CONFIG", filepath.Join(dir, "providers.yaml"))
	var out, errout bytes.Buffer
	invoke := func(args ...string) int {
		out.Reset()
		errout.Reset()
		return ExecuteWithService(args, strings.NewReader(""), &out, &errout, core.Service{})
	}
	if code := invoke("provider", "task", "connect", "yaml", "--formt-json"); code == 0 || !strings.Contains(errout.String(), "--path") {
		t.Fatalf("code=%d err=%s", code, errout.String())
	}
	if code := invoke("provider", "task", "connect", "yaml", "--path", filepath.Join(dir, "tasks.yaml"), "--formt-json"); code != 0 || !json.Valid(out.Bytes()) {
		t.Fatalf("code=%d out=%s err=%s", code, out.String(), errout.String())
	}
	if code := invoke("provider", "task", "info"); code != 0 || json.Valid(out.Bytes()) || !strings.Contains(out.String(), "path:") {
		t.Fatalf("code=%d out=%s err=%s", code, out.String(), errout.String())
	}
	for _, args := range [][]string{{"provider", "task", "info", "--formt-json"}, {"--formt-json", "provider", "task", "info"}} {
		if code := invoke(args...); code != 0 || !json.Valid(out.Bytes()) {
			t.Fatalf("%v code=%d out=%s err=%s", args, code, out.String(), errout.String())
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "providers.yaml")); err != nil {
		t.Fatal(err)
	}
}
