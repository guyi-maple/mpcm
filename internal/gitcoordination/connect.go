package gitcoordination

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os/exec"
	"path/filepath"
	"strings"
)

// Repository 将工作区、worktree 或裸仓库统一解析到共享 Git 数据目录。
// worktree 必须使用 common dir，才能与同一仓库的其他 worktree 共用 refs。
func Repository(ctx context.Context, path string) (string, error) {
	if path == "" {
		path = "."
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	cmd := exec.CommandContext(ctx, "git", "-C", absolute, "rev-parse", "--path-format=absolute", "--git-common-dir")
	b, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("invalid Git repository %q: %w: %s", absolute, err, strings.TrimSpace(string(b)))
	}
	result := strings.TrimSpace(string(b))
	if !filepath.IsAbs(result) {
		return "", fmt.Errorf("Git returned a non-absolute common directory for %q", absolute)
	}
	return filepath.Clean(result), nil
}

// Connect 默认使用当前项目仓库；--path 可选择其他 Git 仓库。
func Connect(ctx context.Context, args []string, in io.Reader, out io.Writer) (map[string]string, error) {
	fs := flag.NewFlagSet("git", flag.ContinueOnError)
	fs.SetOutput(out)
	path := fs.String("path", "", "Git repository (default: current project repository)")
	if err := fs.Parse(args); err != nil {
		return nil, err
	}
	if fs.NArg() != 0 {
		return nil, errors.New("unexpected git provider arguments")
	}
	repo, err := Repository(ctx, *path)
	if err != nil {
		return nil, fmt.Errorf("select Git coordination repository (use --path to specify one): %w", err)
	}
	return map[string]string{"path": repo}, nil
}
