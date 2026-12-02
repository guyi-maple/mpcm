package cli

import (
	"bytes"
	"mpcm/internal/application"
	"os"
	"path/filepath"
	"testing"
)

func TestProjectCommands(t *testing.T) {
	root := t.TempDir()
	input := filepath.Join(root, "input.yaml")
	data := []byte("schemaVersion: 1\nid: demo\nname: Demo\nobjective: Build\ntechnology: {language: Go}\nconstraints: []\nmodules:\n  - id: core\n    name: Core\n    dependencies: []\n")
	if err := os.WriteFile(input, data, 0600); err != nil {
		t.Fatal(err)
	}
	run := func(args ...string) (int, string) {
		var out, diag bytes.Buffer
		code := Execute(args, &out, &diag)
		return code, out.String()
	}
	if code, out := run("--root", root, "init", "--file", input); code != 0 {
		t.Fatalf("init: %s", out)
	}
	if code, out := run("--root", root, "init", "--file", input); code != 2 {
		t.Fatalf("重复初始化: %d %s", code, out)
	}
	if code, out := run("--root", root, "project", "info"); code != 0 || !bytes.Contains([]byte(out), []byte("Build")) {
		t.Fatalf("info: %d %s", code, out)
	}
	if code, out := run("--root", root, "module", "list"); code != 0 || !bytes.Contains([]byte(out), []byte("core")) {
		t.Fatalf("modules: %d %s", code, out)
	}
	newData := bytes.Replace(data, []byte("objective: Build"), []byte("objective: Build better"), 1)
	if err := os.WriteFile(input, newData, 0600); err != nil {
		t.Fatal(err)
	}
	if code, out := run("--root", root, "project", "update", "--file", input, "--expected-hash", "bad"); code != 4 {
		t.Fatalf("conflict: %d %s", code, out)
	}
	if code, out := run("--root", root, "project", "update", "--file", input, "--expected-hash", application.ProjectHash(data)); code != 0 {
		t.Fatalf("update: %d %s", code, out)
	}
	data = newData
	if err := os.WriteFile(filepath.Join(root, ".project", "project.yaml"), append(data, []byte("# changed\n")...), 0600); err != nil {
		t.Fatal(err)
	}
	if code, out := run("--root", root, "project", "info"); code != 7 || !bytes.Contains([]byte(out), []byte("STALE_INDEX")) {
		t.Fatalf("stale: %d %s", code, out)
	}
}
