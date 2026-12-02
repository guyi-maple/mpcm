//go:build !windows

package repository

import "os"

// 同一目录中的重命名原子替换目标文件。
func replaceFile(from, to string) error { return os.Rename(from, to) }
