package view

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestRenderPreservesNestedAndCursor(t *testing.T) {
	var out bytes.Buffer
	renderJSON(&out, []byte(`{"items":[{"id":"A","title":"任务","ready":true}],"nextCursor":"abc","details":{"reason":"缺少依赖"}}`))
	for _, s := range []string{"任务", "A", "abc", "缺少依赖", "是"} {
		if !strings.Contains(out.String(), s) {
			t.Fatalf("缺少 %s：%s", s, out.String())
		}
	}
}
func TestStandaloneExecutable(t *testing.T) {
	_, file, _, _ := runtime.Caller(0)
	root := filepath.Clean(filepath.Join(filepath.Dir(file), "..", ".."))
	bin := t.TempDir()
	suffix := ""
	if runtime.GOOS == "windows" {
		suffix = ".exe"
	}
	cmd := exec.Command("go", "build", "-o", filepath.Join(bin, "mpcm-view"+suffix), "./cmd/mpcm-view")
	cmd.Dir = root
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build mpcm-view: %v %s", err, output)
	}
	project := t.TempDir()
	source := filepath.Join(project, "input.yaml")
	if err := os.WriteFile(source, []byte("schemaVersion: 1\nid: demo\nname: Demo\nobjective: Build\ntechnology: {}\nconstraints: []\nmodules: []\n"), 0600); err != nil {
		t.Fatal(err)
	}
	run := func(args ...string) (string, string, error) {
		cmd := exec.Command(filepath.Join(bin, "mpcm-view"+suffix), args...)
		cmd.Env = append(os.Environ(), "PATH="+bin)
		var out, diag bytes.Buffer
		cmd.Stdout = &out
		cmd.Stderr = &diag
		err := cmd.Run()
		return out.String(), diag.String(), err
	}
	if out, diag, err := run("--root", project, "init", "--file", source); err != nil || !strings.Contains(out, "demo") {
		t.Fatalf("init: %s %s %v", out, diag, err)
	}
	if out, diag, err := run("--root", project, "status"); err != nil || !strings.Contains(out, "total: 0") || strings.Contains(out, `"ok"`) {
		t.Fatalf("status: %s %s %v", out, diag, err)
	}
	if out, diag, err := run("--root", project, "task", "get", "missing"); err == nil || !strings.Contains(diag, "NOT_FOUND") || out != "" {
		t.Fatalf("error: %s %s %v", out, diag, err)
	} else if exit, ok := err.(*exec.ExitError); !ok || exit.ExitCode() != 3 {
		t.Fatalf("exit code: %v", err)
	}
	if out, _, err := run("--help"); err != nil || !strings.Contains(out, "Usage:") {
		t.Fatalf("help: %s %v", out, err)
	}
}

func TestExecutePassesStdin(t *testing.T) {
	root := t.TempDir()
	input := "schemaVersion: 1\nid: demo\nname: Demo\nobjective: Build\ntechnology: {}\nconstraints: []\nmodules: []\n"
	var out, diag bytes.Buffer
	code := Execute([]string{"--root", root, "init", "--file", "-"}, strings.NewReader(input), &out, &diag)
	if code != 0 || !strings.Contains(out.String(), "demo") {
		t.Fatalf("标准输入：%d %s %s", code, out.String(), diag.String())
	}
}
