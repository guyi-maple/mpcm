package gitcoordination

import (
	"bytes"
	"context"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestRepositorySelection(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	repo := filepath.Join(dir, "work")
	bare := filepath.Join(dir, "bare.git")
	for _, args := range [][]string{{"init", repo}, {"init", "--bare", bare}} {
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("%s %v", out, err)
		}
	}
	t.Chdir(repo)
	ctx := context.Background()
	for _, tc := range []struct{ path, want string }{{"", filepath.Join(repo, ".git")}, {repo, filepath.Join(repo, ".git")}, {filepath.Join(repo, ".git"), filepath.Join(repo, ".git")}, {bare, bare}} {
		got, err := Repository(ctx, tc.path)
		if err != nil || got != tc.want {
			t.Errorf("%q: %q %v", tc.path, got, err)
		}
	}
	if _, err := Repository(ctx, filepath.Join(dir, "missing")); err == nil {
		t.Fatal("nonexistent repository accepted")
	}
	settings, err := Connect(ctx, nil, strings.NewReader(""), &bytes.Buffer{})
	if err != nil || settings["path"] != filepath.Join(repo, ".git") {
		t.Fatalf("%v %v", settings, err)
	}
}

func TestLinkedWorktreeUsesCommonRepository(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	repo := filepath.Join(dir, "main")
	other := filepath.Join(dir, "linked")
	for _, args := range [][]string{{"init", repo}, {"-C", repo, "-c", "user.name=test", "-c", "user.email=test@example.invalid", "commit", "--allow-empty", "-m", "initial"}, {"-C", repo, "worktree", "add", "-b", "linked", other}} {
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %s %v", args, out, err)
		}
	}
	first, err := Repository(context.Background(), repo)
	if err != nil {
		t.Fatal(err)
	}
	second, err := Repository(context.Background(), other)
	if err != nil {
		t.Fatal(err)
	}
	if first != second {
		t.Fatalf("worktrees do not share common directory: %s != %s", first, second)
	}
}
