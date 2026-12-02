package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCLIProjectValidationBoundaries(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "project.yaml")
	base := "schemaVersion: 1\nid: demo\nname: Demo\nobjective: Build\ntechnology: {}\nconstraints: []\nmodules:\n  - id: a\n    name: A\n    dependencies: [b]\n  - id: b\n    name: B\n    dependencies: [a]\n"
	var out, diag bytes.Buffer
	if err := os.WriteFile(path, []byte(base), 0600); err != nil {
		t.Fatal(err)
	}
	code := Execute([]string{"--root", root, "init", "--file", path}, &out, &diag)
	if code != 2 || !strings.Contains(out.String(), "a -> b -> a") {
		t.Fatalf("循环依赖: %d %s", code, out.String())
	}
	if _, err := os.Stat(filepath.Join(root, ".project")); !os.IsNotExist(err) {
		t.Fatalf("校验失败不应创建工作区: %v", err)
	}
	out.Reset()
	diag.Reset()
	code = Execute([]string{"--root", root, "project", "info"}, &out, &diag)
	if code != 3 || !strings.Contains(out.String(), "NOT_FOUND") {
		t.Fatalf("缺少工作区: %d %s", code, out.String())
	}
}
func TestBulkInputRejectsInvalidSchema(t *testing.T) {
	for _, input := range []string{"schemaVersion: 1\nupdates:\n - id: x\n   id: y\n", "schemaVersion: 1\nupdates: &x []\n", "schemaVersion: 1\nupdates: []\n", "schemaVersion: 1\nupdates: [{id: x, unexpected: true}]\n"} {
		if _, err := readBulk(strings.NewReader(input), "core"); err == nil {
			t.Fatalf("应拒绝 %s", input)
		}
	}
}
func TestJSONErrorProtocol(t *testing.T) {
	for _, args := range [][]string{{"--limit", "201", "version"}, {"--format", "bogus", "version"}, {"task", "get"}} {
		var out, diag bytes.Buffer
		code := Execute(args, &out, &diag)
		var result struct {
			OK    bool `json:"ok"`
			Error struct {
				Code string `json:"code"`
			} `json:"error"`
		}
		if code != 2 || json.Unmarshal(out.Bytes(), &result) != nil || result.OK || result.Error.Code == "" || diag.Len() == 0 {
			t.Fatalf("%v: %d %s %s", args, code, out.String(), diag.String())
		}
	}
}
