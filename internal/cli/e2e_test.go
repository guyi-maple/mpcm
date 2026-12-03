package cli

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
	"mpcm/internal/domain"
)

// 在独立进程执行真实 CLI 入口，避免仅验证进程内调用。
func TestE2EProcess(t *testing.T) {
	raw := os.Getenv("MPCM_E2E_ARGS")
	if raw == "" {
		return
	}
	var args []string
	if err := json.Unmarshal([]byte(raw), &args); err != nil {
		os.Exit(99)
	}
	os.Exit(ExecuteWithInput(args, os.Stdin, os.Stdout, os.Stderr))
}

type e2eResponse struct {
	OK    bool            `json:"ok"`
	Data  json.RawMessage `json:"data"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

func e2eCmd(t *testing.T, root string, args ...string) *exec.Cmd {
	t.Helper()
	args = append([]string{"--root", root, "--format", "json"}, args...)
	b, _ := json.Marshal(args)
	c := exec.Command(os.Args[0], "-test.run=^TestE2EProcess$")
	c.Env = append(os.Environ(), "MPCM_E2E_ARGS="+string(b))
	return c
}
func e2eRun(t *testing.T, root string, args ...string) e2eResponse {
	t.Helper()
	c := e2eCmd(t, root, args...)
	out, err := c.Output()
	if err != nil {
		t.Fatalf("%v: %s %v", args, out, err)
	}
	var r e2eResponse
	if err = json.Unmarshal(out, &r); err != nil || !r.OK {
		t.Fatalf("%v: %s %v", args, out, err)
	}
	return r
}
func e2eGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	c := exec.Command("git", append([]string{"-C", dir}, args...)...)
	if b, err := c.CombinedOutput(); err != nil {
		t.Fatalf("git: %s %v", b, err)
	}
}
func e2eHash(b []byte) string { s := sha256.Sum256(b); return hex.EncodeToString(s[:]) }

type e2eChange struct {
	Version int    `json:"version"`
	Session string `json:"sessionId"`
	Hash    string `json:"contextHash"`
}

func e2eClaim(t *testing.T, root, id string) e2eChange {
	t.Helper()
	r := e2eRun(t, root, "task", "claim", id, "--actor", "agent")
	var c e2eChange
	if err := json.Unmarshal(r.Data, &c); err != nil {
		t.Fatal(err)
	}
	return c
}
func TestGitCloneAndCLIRecoveryEndToEnd(t *testing.T) {
	base := t.TempDir()
	// 同时覆盖 Windows 常见的中文、空格路径及编辑器生成的 CRLF 输入。
	src := filepath.Join(base, "中文 source")
	if err := os.Mkdir(src, 0755); err != nil {
		t.Fatal(err)
	}
	e2eGit(t, src, "init", "-b", "main")
	e2eGit(t, src, "config", "user.name", "test")
	e2eGit(t, src, "config", "user.email", "test@example.com")
	project := filepath.Join(base, "project.yaml")
	design := filepath.Join(base, "design.md")
	tasks := filepath.Join(base, "tasks.yaml")
	files := map[string]string{project: "schemaVersion: 1\nid: demo\nname: Demo\nobjective: test\ntechnology: {}\nconstraints: []\niterations:\n  - id: core\n    name: Core\n    dependencies: []\n", design: "## X\n<!-- pcm:section=x -->\ndesign\n", tasks: "schemaVersion: 1\niterationId: core\ntasks:\n  - id: A\n    title: A\n    description: body\n    designRefs: []\n    acceptanceCriteria: [works]\n  - id: B\n    title: B\n    description: body\n    designRefs: []\n    acceptanceCriteria: []\n  - id: C\n    title: C\n    description: body\n    designRefs: []\n    acceptanceCriteria: []\n"}
	for path, data := range files {
		data = strings.ReplaceAll(data, "\n", "\r\n")
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	e2eRun(t, src, "init", "--file", project)
	e2eRun(t, src, "iteration", "import", "core", "--design", design, "--tasks", tasks)
	a := e2eClaim(t, src, "A")
	evidence := filepath.Join(base, "evidence.yaml")
	content := fmt.Sprintf("schemaVersion: 1\ncontextHash: %s\ncodeRevision: fixture\nchecks:\n  - criterion: works\n    passed: true\n    evidence: verified\ntests:\n  - command: test\n    exitCode: 0\n    summary: passed\n", a.Hash)
	if err := os.WriteFile(evidence, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	e2eRun(t, src, "task", "update", "A", "--status", "review", "--actor", "agent", "--session", a.Session, "--expected-version", fmt.Sprint(a.Version), "--evidence-file", evidence)
	e2eRun(t, src, "task", "update", "A", "--status", "completed", "--actor", "agent", "--session", a.Session, "--expected-version", fmt.Sprint(a.Version+1))
	if err := os.WriteFile(filepath.Join(src, ".gitignore"), []byte(".project/locks/\n.project/operation.json\n"), 0644); err != nil {
		t.Fatal(err)
	}
	e2eGit(t, src, "add", ".gitignore", ".project")
	e2eGit(t, src, "commit", "-m", "state")
	clone := filepath.Join(base, "中文 clone")
	e2eGit(t, base, "clone", src, clone)
	e2eRun(t, clone, "validate")
	got := e2eRun(t, clone, "task", "get", "A")
	if !bytes.Contains(got.Data, []byte(`"completed"`)) || !bytes.Contains(got.Data, []byte(`"verified"`)) || !bytes.Contains(got.Data, []byte(`"fixture"`)) {
		t.Fatalf("lost state or evidence: %s", got.Data)
	}
	// 并发进程共享同一副本，仅允许一个领取。
	cmds := []*exec.Cmd{e2eCmd(t, clone, "task", "claim", "B", "--actor", "agent"), e2eCmd(t, clone, "task", "claim", "B", "--actor", "agent")}
	for _, c := range cmds {
		if err := c.Start(); err != nil {
			t.Fatal(err)
		}
	}
	success := 0
	for _, c := range cmds {
		if err := c.Wait(); err == nil {
			success++
		}
	}
	if success != 1 {
		t.Fatalf("concurrent successes: %d", success)
	}
	e2eClaim(t, clone, "C")
	// 模拟日志持久化及首个任务文件完成替换后的崩溃。
	type entry struct {
		Path    string  `json:"path"`
		OldHash *string `json:"oldHash"`
		NewHash string  `json:"newHash"`
		Data    []byte  `json:"data"`
	}
	journal := struct {
		Version int     `json:"version"`
		Files   []entry `json:"files"`
	}{Version: 1}
	for _, id := range []string{"B", "C"} {
		rel := filepath.Join(".project", "iterations", "core", "task-"+id+".yaml")
		path := filepath.Join(clone, rel)
		old, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var task domain.StoredTask
		if err = yaml.Unmarshal(old, &task); err != nil {
			t.Fatal(err)
		}
		task.State.Status = "blocked"
		task.State.Reason = "interrupted"
		task.State.Version++
		task.State.Owner = ""
		task.State.SessionID = ""
		task.State.LeaseUntil = ""
		newData, err := yaml.Marshal(task)
		if err != nil {
			t.Fatal(err)
		}
		oldHash := e2eHash(old)
		journal.Files = append(journal.Files, entry{rel, &oldHash, e2eHash(newData), newData})
	}
	raw, err := json.Marshal(journal)
	if err != nil {
		t.Fatal(err)
	}
	journalPath := filepath.Join(clone, ".project", "operation.json")
	if err = os.WriteFile(journalPath, raw, 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(clone, journal.Files[0].Path), journal.Files[0].Data, 0600); err != nil {
		t.Fatal(err)
	}
	e2eRun(t, clone, "validate")
	for _, id := range []string{"B", "C"} {
		r := e2eRun(t, clone, "task", "get", id)
		if !bytes.Contains(r.Data, []byte(`"blocked"`)) || !bytes.Contains(r.Data, []byte(`"interrupted"`)) {
			t.Fatalf("recovery %s: %s", id, r.Data)
		}
	}
	if _, err = os.Stat(journalPath); !os.IsNotExist(err) {
		t.Fatalf("journal remains: %v", err)
	}
	// 恢复期间出现第三方修改必须报冲突，保留数据和日志。
	journal.Files[0].OldHash = &journal.Files[0].NewHash
	raw, err = json.Marshal(journal)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(journalPath, raw, 0600); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(clone, journal.Files[0].Path)
	if err = os.WriteFile(target, []byte("external change"), 0600); err != nil {
		t.Fatal(err)
	}
	c := e2eCmd(t, clone, "validate")
	out, err := c.Output()
	if err == nil || !strings.Contains(string(out), "conflict") {
		t.Fatalf("expected conflict: %s %v", out, err)
	}
	data, err := os.ReadFile(target)
	if err != nil || string(data) != "external change" {
		t.Fatalf("external change lost: %s %v", data, err)
	}
	if _, err = os.Stat(journalPath); err != nil {
		t.Fatalf("journal lost: %v", err)
	}
}
