package gitcoordination

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os/exec"
	"path/filepath"
	"strings"
)

// Connect requests and validates this provider's repository path.
func Connect(ctx context.Context, args []string, in io.Reader, out io.Writer) (map[string]string, error) {
	fs := flag.NewFlagSet("git", flag.ContinueOnError)
	fs.SetOutput(out)
	path := fs.String("path", "", "shared Git repository path")
	if err := fs.Parse(args); err != nil {
		return nil, err
	}
	if fs.NArg() != 0 {
		return nil, errors.New("unexpected git provider arguments")
	}
	if *path == "" {
		if _, err := fmt.Fprint(out, "Git repository path: "); err != nil {
			return nil, err
		}
		line, err := bufio.NewReader(in).ReadString('\n')
		if err != nil && !errors.Is(err, io.EOF) {
			return nil, err
		}
		*path = strings.TrimSpace(line)
	}
	if *path == "" {
		return nil, errors.New("Git repository path is required")
	}
	absolute, err := filepath.Abs(*path)
	if err != nil {
		return nil, err
	}
	b, err := exec.CommandContext(ctx, "git", "--git-dir", absolute, "rev-parse", "--git-dir").CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("invalid Git repository: %w: %s", err, strings.TrimSpace(string(b)))
	}
	return map[string]string{"path": absolute}, nil
}
