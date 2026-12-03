package application

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"mpcm/internal/repository"
	"mpcm/internal/workspace"
)

func gitCommand(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	b, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("git %s: %s: %w", strings.Join(args, " "), strings.TrimSpace(string(b)), err)
	}
	return strings.TrimSpace(string(b)), nil
}

// MigrateShared 先在临时目录复制和验证，再原子启用共享状态；原始文件保留。
func MigrateShared(ctx context.Context, source string) (string, error) {
	target, err := workspace.SharedRoot(source)
	if err != nil {
		return "", fmt.Errorf("shared state requires a Git worktree: %w", err)
	}
	legacy := false
	if _, err = os.Lstat(target); err == nil {
		info, e := os.Stat(filepath.Join(target, ".git"))
		if e != nil || !info.IsDir() {
			return "", fmt.Errorf("shared state already exists at %s", target)
		}
		legacy = true
	} else if !os.IsNotExist(err) {
		return "", err
	}
	dataRoot := source
	if legacy {
		dataRoot = target
		// 迁移始终持有主工作区锁；旧目录锁必须在 Windows 重命名前释放。
		migrationLock, err := repository.OpenFileSession(ctx, source)
		if err != nil {
			return "", err
		}
		defer migrationLock.Close()
	}
	lock, err := repository.OpenFileSession(ctx, dataRoot)
	if err != nil {
		return "", err
	}
	defer lock.Close()
	parent := filepath.Dir(target)
	temp, err := os.MkdirTemp(parent, ".mpcm-migrate-*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(temp)
	src := filepath.Join(dataRoot, ".project")
	dst := filepath.Join(temp, ".project")
	err = filepath.WalkDir(src, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		if rel == "locks" && d.IsDir() {
			return filepath.SkipDir
		}
		if rel == "operation.json" || rel == "operation.json.new" {
			return fmt.Errorf("unfinished operation: %s", rel)
		}
		if d.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("symlink not allowed in project data: %s", rel)
		}
		to := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(to, 0755)
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("unsupported project file: %s", rel)
		}
		in, err := os.Open(path)
		if err != nil {
			return err
		}
		defer in.Close()
		out, err := os.OpenFile(to, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			return err
		}
		_, err = io.Copy(out, in)
		if err == nil {
			err = out.Sync()
		}
		if closeErr := out.Close(); err == nil {
			err = closeErr
		}
		return err
	})
	if err != nil {
		return "", err
	}
	if err = Validate(ctx, temp); err != nil {
		return "", fmt.Errorf("copied state invalid: %w", err)
	}
	if err = os.WriteFile(filepath.Join(temp, ".gitignore"), []byte(".project/locks/\n.project/operation.json\n.project/operation.json.new\n.project/handoffs/\n"), 0644); err != nil {
		return "", err
	}
	// 状态提交使用当前仓库的 orphan 分支，不切换代码 worktree。
	stage, err := os.MkdirTemp(parent, ".mpcm-worktree-*")
	if err != nil {
		return "", err
	}
	if err = os.Remove(stage); err != nil {
		return "", err
	}
	if _, err = gitCommand(source, "worktree", "add", "--orphan", "-b", "mpcm/state", stage); err != nil {
		return "", err
	}
	active := true
	defer func() {
		if active {
			_, _ = gitCommand(source, "worktree", "remove", "--force", stage)
		}
	}()
	if err = os.Rename(dst, filepath.Join(stage, ".project")); err != nil {
		return "", err
	}
	if err = os.Rename(filepath.Join(temp, ".gitignore"), filepath.Join(stage, ".gitignore")); err != nil {
		return "", err
	}
	if _, err = gitCommand(stage, "add", "--", ".gitignore", ".project"); err != nil {
		return "", err
	}
	if _, err = gitCommand(stage, "-c", "user.name=mpcm", "-c", "user.email=mpcm@localhost", "commit", "-m", "Initialize project state"); err != nil {
		return "", err
	}
	backup := ""
	if legacy {
		backup, err = os.MkdirTemp(parent, ".mpcm-legacy-*")
		if err != nil {
			return "", err
		}
		if err = os.Remove(backup); err != nil {
			return "", err
		}
		// Windows 不允许重命名包含已打开锁文件的目录。复制、校验及提交完成后
		// 才释放旧锁；主工作区锁仍串行化迁移，旧工作区应先停止其他写入者。
		if err = lock.Close(); err != nil {
			return "", err
		}
		if err = os.Rename(target, backup); err != nil {
			return "", err
		}
	}
	if _, err = gitCommand(source, "worktree", "move", stage, target); err != nil {
		if backup != "" {
			_ = os.Rename(backup, target)
		}
		return "", err
	}
	active = false

	return target, nil
}

// SyncShared 只提交状态目录，拒绝分叉，不自动合并任务冲突。
func SyncShared(ctx context.Context, root string) (string, error) {
	return SyncSharedWithOptions(ctx, root, SyncOptions{})
}

func SyncSharedWithOptions(ctx context.Context, root string, opts SyncOptions) (string, error) {
	lock, err := repository.OpenFileSession(ctx, root)
	if err != nil {
		return "", err
	}
	defer lock.Close()
	// 持锁时直接检查存储，避免重新取得同一把锁。
	if err = validateUnlocked(root); err != nil {
		return "", err
	}
	branch, err := gitCommand(root, "branch", "--show-current")
	if err != nil || branch != "mpcm/state" {
		return "", fmt.Errorf("shared state must be on mpcm/state branch")
	}
	existing, err := gitCommand(root, "diff", "--cached", "--name-only")
	if err != nil {
		return "", err
	}
	for _, name := range strings.Split(existing, "\n") {
		if name != "" && !strings.HasPrefix(name, ".project/") {
			return "", fmt.Errorf("unrelated staged file in shared state: %s", name)
		}
	}
	if _, err = gitCommand(root, "add", "-A", "--", ".project"); err != nil {
		return "", err
	}
	staged, err := gitCommand(root, "diff", "--cached", "--name-only")
	if err != nil {
		return "", err
	}
	if staged != "" {
		if _, err = gitCommand(root, "-c", "user.name=mpcm", "-c", "user.email=mpcm@localhost", "commit", "-m", "Update project state"); err != nil {
			return "", err
		}
	}
	remote, err := networkGit(ctx, root, opts, "ls-remote", "--heads", "origin", "refs/heads/mpcm/state")
	if err != nil {
		return "", err
	}
	if remote != "" {
		if _, err = networkGit(ctx, root, opts, "fetch", "--no-tags", "origin", "refs/heads/mpcm/state:refs/remotes/origin/mpcm-state"); err != nil {
			return "", err
		}
		if _, err = gitCommand(root, "merge", "--ff-only", "refs/remotes/origin/mpcm-state"); err != nil {
			return "", &SyncError{Code: "SYNC_DIVERGED", Message: "state branches diverged; local commit retained; resolve explicitly"}
		}
	}
	if err = validateUnlocked(root); err != nil {
		return "", fmt.Errorf("synchronized state invalid; local changes retained: %w", err)
	}
	if _, err = networkGit(ctx, root, opts, "push", "origin", "HEAD:refs/heads/mpcm/state"); err != nil {
		return "", fmt.Errorf("state push failed; local commit retained: %w", err)
	}
	return gitCommand(root, "rev-parse", "HEAD")
}

// AttachShared 从已存在的远端状态分支建立共享副本，不覆盖本地旧数据。
func AttachShared(ctx context.Context, source string) (string, error) {
	if _, err := os.Lstat(filepath.Join(source, ".project")); err == nil {
		return "", fmt.Errorf("local .project exists; back it up and reconcile it before attaching remote state")
	} else if !os.IsNotExist(err) {
		return "", err
	}
	target, err := workspace.SharedRoot(source)
	if err != nil {
		return "", err
	}
	if _, err = os.Lstat(target); err == nil {
		return "", fmt.Errorf("shared state already exists at %s", target)
	} else if !os.IsNotExist(err) {
		return "", err
	}
	if _, err = gitCommand(source, "fetch", "--no-tags", "origin", "refs/heads/mpcm/state:refs/remotes/origin/mpcm-state"); err != nil {
		return "", err
	}
	temp, err := os.MkdirTemp(filepath.Dir(target), ".mpcm-worktree-*")
	if err != nil {
		return "", err
	}
	if err = os.Remove(temp); err != nil {
		return "", err
	}
	if _, err = gitCommand(source, "worktree", "add", "-b", "mpcm/state", temp, "refs/remotes/origin/mpcm-state"); err != nil {
		return "", err
	}
	active := true
	defer func() {
		if active {
			_, _ = gitCommand(source, "worktree", "remove", "--force", temp)
		}
	}()
	if err = Validate(ctx, temp); err != nil {
		return "", fmt.Errorf("remote state invalid: %w", err)
	}
	if _, err = gitCommand(source, "worktree", "move", temp, target); err != nil {
		return "", err
	}
	active = false
	return target, nil
}
