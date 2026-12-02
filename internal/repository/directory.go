package repository

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// EnsureDir 安全创建工作区内单级目录，并持久化父目录目录项。
func EnsureDir(root, rel string) error {
	path, err := safePath(root, rel)
	if err != nil {
		return err
	}
	info, err := os.Lstat(path)
	if err == nil {
		if !info.IsDir() {
			return fmt.Errorf("not a directory: %s", rel)
		}
		return nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err = os.Mkdir(path, 0700); err != nil {
		return err
	}
	return syncDir(filepath.Dir(path))
}
