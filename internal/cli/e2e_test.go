package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTaskWorkflow(t *testing.T) {
	root := t.TempDir()
	write := func(name, body string) string {
		path := filepath.Join(root, name)
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	project := write("project.yaml", "schemaVersion: 1\nid: demo\nname: Demo\nobjective: Build\ntechnology: {}\nconstraints: [test]\nmodules:\n  - id: core\n    name: Core\n    dependencies: []\n")
	design := write("design.md", "## 设计\n<!-- pcm:section=core -->\n具体要求\n")
	tasks := write("tasks.yaml", "schemaVersion: 1\nmoduleId: core\ntasks:\n  - id: T-1\n    title: 任务\n    description: 实现\n    designRefs: [{module: core, section: core}]\n    acceptanceCriteria: [test passes]\n")
	run := func(args ...string) map[string]any {
		var out, diag bytes.Buffer
		all := append([]string{"--root", root}, args...)
		if code := Execute(all, &out, &diag); code != 0 {
			t.Fatalf("%v: %d %s %s", args, code, out.String(), diag.String())
		}
		var response struct {
			Data map[string]any `json:"data"`
		}
		if err := json.Unmarshal(out.Bytes(), &response); err != nil {
			t.Fatal(err)
		}
		return response.Data
	}
	run("init", "--file", project)
	run("module", "import", "core", "--design", design, "--tasks", tasks)
	run("validate")
	ctx := run("task", "context", "T-1")
	claim := run("task", "claim", "T-1", "--actor", "agent")
	if ctx["contextHash"] != claim["contextHash"] {
		t.Fatalf("哈希不一致: %v %v", ctx, claim)
	}
	evidence := write("evidence.yaml", fmt.Sprintf("schemaVersion: 1\ncontextHash: %s\ncodeRevision: revision\nchecks:\n  - criterion: test passes\n    passed: true\n    evidence: verified\ntests:\n  - command: go test ./...\n    exitCode: 0\n    summary: passed\n", claim["contextHash"]))
	run("task", "update", "T-1", "--status", "review", "--actor", "agent", "--expected-version", "2", "--evidence-file", evidence)
	run("task", "update", "T-1", "--status", "completed", "--actor", "agent", "--expected-version", "3")
	status := run("status")
	if status["completed"] != float64(1) {
		t.Fatalf("状态: %+v", status)
	}
}

func TestBulkUpdateAtomicCLI(t *testing.T) {
	root := t.TempDir()
	write := func(name, body string) string {
		p := filepath.Join(root, name)
		if err := os.WriteFile(p, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	project := write("project.yaml", "schemaVersion: 1\nid: demo\nname: Demo\nobjective: Build\ntechnology: {}\nconstraints: []\nmodules:\n  - id: core\n    name: Core\n    dependencies: []\n")
	design := write("design.md", "# Design\n")
	tasks := write("tasks.yaml", "schemaVersion: 1\nmoduleId: core\ntasks:\n  - id: A\n    title: A\n    description: A\n    designRefs: []\n    acceptanceCriteria: []\n  - id: B\n    title: B\n    description: B\n    designRefs: []\n    acceptanceCriteria: []\n")
	run := func(args ...string) (int, string) {
		var out, diag bytes.Buffer
		code := Execute(append([]string{"--root", root}, args...), &out, &diag)
		return code, out.String()
	}
	for _, args := range [][]string{{"init", "--file", project}, {"module", "import", "core", "--design", design, "--tasks", tasks}, {"task", "claim", "A", "--actor", "agent"}, {"task", "claim", "B", "--actor", "agent"}} {
		if code, out := run(args...); code != 0 {
			t.Fatalf("%v %d %s", args, code, out)
		}
	}
	file := write("bulk.yaml", "schemaVersion: 1\nupdates:\n  - id: A\n    status: blocked\n    expectedVersion: 2\n    actor: agent\n    reason: waiting\n  - id: B\n    status: blocked\n    expectedVersion: 1\n    actor: agent\n    reason: waiting\n")
	if code, out := run("task", "bulk-update", "--module", "core", "--file", file); code != 4 || !strings.Contains(out, `"currentVersion":2`) {
		t.Fatalf("批量冲突: %d %s", code, out)
	}
	if code, out := run("task", "get", "A"); code != 0 || !strings.Contains(out, `"status":"running"`) {
		t.Fatalf("批量回滚: %d %s", code, out)
	}
}
