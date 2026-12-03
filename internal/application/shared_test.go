package application

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"mpcm/internal/workspace"
)

func testGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	c := exec.Command("git", append([]string{"-C", dir}, args...)...)
	b, err := c.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %s %v", args, b, err)
	}
	return string(b)
}
func TestSharedMigrationWorktreesAndSync(t *testing.T) {
	base := t.TempDir()
	remote := filepath.Join(base, "remote.git")
	testGit(t, base, "init", "--bare", remote)
	source := filepath.Join(base, "source")
	if err := os.Mkdir(source, 0755); err != nil {
		t.Fatal(err)
	}
	testGit(t, source, "init", "-b", "main")
	testGit(t, source, "config", "user.name", "test")
	testGit(t, source, "config", "user.email", "test@example.com")
	testGit(t, source, "remote", "add", "origin", remote)
	if err := os.WriteFile(filepath.Join(source, "README"), []byte("repo"), 0644); err != nil {
		t.Fatal(err)
	}
	testGit(t, source, "add", "README")
	testGit(t, source, "commit", "-m", "init")
	ctx := context.Background()
	project := []byte("schemaVersion: 1\nid: demo\nname: Demo\nobjective: test\ntechnology: {}\nconstraints: []\niterations:\n  - id: core\n    name: Core\n    dependencies: []\n")
	tasks := []byte("schemaVersion: 1\niterationId: core\ntasks:\n  - id: A\n    title: A\n    description: body\n    designRefs: []\n    acceptanceCriteria: []\n")
	if _, err := Init(ctx, source, project); err != nil {
		t.Fatal(err)
	}
	if err := ImportModule(ctx, source, "core", []byte("## X\n<!-- pcm:section=x -->\n"), tasks); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(source, "staged"), []byte("keep"), 0644); err != nil {
		t.Fatal(err)
	}
	testGit(t, source, "add", "staged")
	before := testGit(t, source, "diff", "--cached", "--name-only")
	shared, err := MigrateShared(ctx, source)
	if err != nil {
		t.Fatal(err)
	}
	if after := testGit(t, source, "diff", "--cached", "--name-only"); before != after {
		t.Fatalf("code staging changed: %q -> %q", before, after)
	}
	commonSource := strings.TrimSpace(testGit(t, source, "rev-parse", "--git-common-dir"))
	commonShared := strings.TrimSpace(testGit(t, shared, "rev-parse", "--path-format=absolute", "--git-common-dir"))
	if !filepath.IsAbs(commonSource) {
		commonSource = filepath.Join(source, commonSource)
	}
	// Windows 的 Git 可能返回长文件名，而临时目录使用 8.3 短文件名；比较文件身份。
	sourceInfo, sourceErr := os.Stat(commonSource)
	sharedInfo, sharedErr := os.Stat(commonShared)
	if sourceErr != nil || sharedErr != nil || !os.SameFile(sourceInfo, sharedInfo) {
		t.Fatalf("state uses another Git repository: %q %q", commonSource, commonShared)
	}
	if tracked := testGit(t, shared, "ls-files", ".project/locks"); strings.TrimSpace(tracked) != "" {
		t.Fatalf("lock tracked: %s", tracked)
	}
	if _, err = os.Stat(filepath.Join(source, ".project", "project.yaml")); err != nil {
		t.Fatal("backup missing", err)
	}
	other := filepath.Join(base, "other")
	testGit(t, source, "worktree", "add", "-b", "feature", other)
	for _, dir := range []string{source, other} {
		got, err := workspace.Discover("", dir)
		if err != nil || got != shared {
			t.Fatalf("discover: %s %v", got, err)
		}
	}
	headBefore := testGit(t, shared, "rev-parse", "HEAD")
	check, err := CheckShared(ctx, shared, SyncOptions{})
	if err != nil || check.BranchExists || check.WriteAccess != "not_checked" {
		t.Fatalf("check: %+v %v", check, err)
	}
	if headAfter := testGit(t, shared, "rev-parse", "HEAD"); headAfter != headBefore {
		t.Fatal("check changed branch")
	}
	if _, err = Claim(ctx, shared, "A", "actor", time.Hour); err != nil {
		t.Fatal(err)
	}
	if _, err = Claim(ctx, shared, "A", "other", time.Hour); err == nil {
		t.Fatal("duplicate claim")
	}
	if _, err = SyncShared(ctx, shared); err != nil {
		t.Fatal(err)
	}
	result, err := CheckShared(ctx, shared, SyncOptions{})
	if err != nil || !result.BranchExists {
		t.Fatalf("published branch check: %+v %v", result, err)
	}
	testGit(t, source, "fetch", "origin", "refs/heads/mpcm/state")
	testGit(t, source, "cat-file", "-e", "FETCH_HEAD:.project/iterations/core/task-A.yaml")
	// 另一份克隆可连接远端状态；出现分叉时保留本地提交并拒绝覆盖。
	clone := filepath.Join(base, "clone")
	testGit(t, base, "clone", remote, clone)
	attached, err := AttachShared(ctx, clone)
	if err != nil {
		t.Fatal(err)
	}
	change, err := GetTask(ctx, attached, "A")
	if err != nil || change.Status != "running" {
		t.Fatalf("attach: %+v %v", change, err)
	}
	p1 := filepath.Join(shared, ".project", "note-a")
	p2 := filepath.Join(attached, ".project", "note-b")
	if err = os.WriteFile(p1, []byte("one"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err = SyncShared(ctx, shared); err != nil {
		t.Fatal(err)
	}
	if _, err = SyncShared(ctx, attached); err != nil {
		t.Fatalf("fast-forward: %v", err)
	}
	if err = os.WriteFile(p1, []byte("updated"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err = SyncShared(ctx, shared); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(p2, []byte("two"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err = SyncShared(ctx, attached); err == nil {
		t.Fatal("divergent update accepted")
	}
	if b, err := os.ReadFile(p2); err != nil || string(b) != "two" {
		t.Fatalf("local state lost: %s %v", b, err)
	}

}

func TestAttachRefusesExistingLocalProject(t *testing.T) {
	root := t.TempDir()
	testGit(t, root, "init", "-b", "main")
	if err := os.Mkdir(filepath.Join(root, ".project"), 0755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(root, ".project", "project.yaml")
	if err := os.WriteFile(file, []byte("old data"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := AttachShared(context.Background(), root); err == nil {
		t.Fatal("expected local data conflict")
	}
	data, err := os.ReadFile(file)
	if err != nil || string(data) != "old data" {
		t.Fatalf("old data changed: %q %v", data, err)
	}
}

func TestMigrateLegacyIndependentStatePreservesData(t *testing.T) {
	root := t.TempDir()
	testGit(t, root, "init", "-b", "main")
	testGit(t, root, "config", "user.name", "test")
	testGit(t, root, "config", "user.email", "test@example.com")
	legacy := filepath.Join(root, ".mpcm-state")
	if err := os.Mkdir(legacy, 0755); err != nil {
		t.Fatal(err)
	}
	testGit(t, legacy, "init", "-b", "mpcm/state")
	project := []byte("schemaVersion: 1\nid: saved\nname: Saved\nobjective: test\ntechnology: {}\nconstraints: []\niterations: []\n")
	if _, err := Init(context.Background(), legacy, project); err != nil {
		t.Fatal(err)
	}
	target, err := MigrateShared(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	p, _, err := ReadProject(context.Background(), target)
	if err != nil || p.ID != "saved" {
		t.Fatalf("migrated: %+v %v", p, err)
	}
	backups, err := filepath.Glob(filepath.Join(root, ".mpcm-legacy-*"))
	if err != nil || len(backups) != 1 {
		t.Fatalf("backup: %v %v", backups, err)
	}
	if _, err = os.Stat(filepath.Join(backups[0], ".project", "project.yaml")); err != nil {
		t.Fatal(err)
	}
}
