//go:build !windows

package repository

import "os"

// syncDir 持久化目录项变更，避免断电后重命名或删除丢失。
func syncDir(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return f.Sync()
}
