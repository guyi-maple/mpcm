//go:build windows

package repository

// Windows 不提供 Go 标准库支持的目录 fsync；进程崩溃恢复仍可用。
func syncDir(path string) error { return nil }
