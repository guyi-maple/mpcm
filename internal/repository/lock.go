package repository

import (
	"context"
	"github.com/gofrs/flock"
	"os"
	"path/filepath"
	"time"
)

// Lock 持有跨进程工作区排他锁，调用者必须释放。
type Lock struct{ file *flock.Flock }

func Acquire(ctx context.Context, projectDir string) (*Lock, error) {
	dir, err := safePath(projectDir, filepath.Join(".project", "locks"))
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	lockPath, err := safePath(projectDir, filepath.Join(".project", "locks", "workspace.lock"))
	if err != nil {
		return nil, err
	}
	f := flock.New(lockPath)
	ok, err := f.TryLockContext(ctx, 50*time.Millisecond)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, ctx.Err()
	}
	return &Lock{file: f}, nil
}
func (l *Lock) Close() error { return l.file.Unlock() }
