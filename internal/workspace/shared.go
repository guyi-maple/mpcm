package workspace

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// SharedRoot 使用主 worktree 的固定目录，使同一仓库的关联 worktree 共用状态。
func SharedRoot(dir string) (string, error) {
	cmd := exec.Command("git", "-C", dir, "worktree", "list", "--porcelain")
	b, err := cmd.Output()
	if err != nil {
		return "", err
	}
	first, _, _ := strings.Cut(string(b), "\n")
	if !strings.HasPrefix(first, "worktree ") {
		return "", fmt.Errorf("cannot identify main worktree")
	}
	main := strings.TrimPrefix(first, "worktree ")
	return filepath.Join(main, ".mpcm-state"), nil
}
func sharedIfPresent(dir string) (string, bool, error) {
	root, err := SharedRoot(dir)
	if err != nil {
		return "", false, nil
	}
	_, err = os.Stat(root)
	if os.IsNotExist(err) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	// 不回退到旧状态：损坏或未完成的迁移必须明确报告。
	if s, err := os.Stat(filepath.Join(root, ".project", "project.yaml")); err != nil || !s.Mode().IsRegular() {
		return "", false, fmt.Errorf("shared state is incomplete at %s", root)
	}
	return root, true, nil
}
