package repository

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// operation 将新内容持久化到日志；旧哈希用于识别外部并发修改。
type operation struct {
	Version int             `json:"version"`
	Files   []operationFile `json:"files"`
}
type operationFile struct {
	Path    string  `json:"path"`
	OldHash *string `json:"oldHash"`
	NewHash string  `json:"newHash"`
	Data    []byte  `json:"data"`
}

func operationPath(root string) string { return filepath.Join(root, ".project", "operation.json") }
func targetPath(root, rel string) (string, error) {
	if !strings.HasPrefix(rel, ".project"+string(filepath.Separator)) || rel == filepath.Join(".project", "operation.json") || strings.HasPrefix(rel, filepath.Join(".project", "locks")+string(filepath.Separator)) {
		return "", fmt.Errorf("invalid operation path %q", rel)
	}
	return safePath(root, rel)
}
func fileHash(path string) (*string, error) {
	b, err := safeRead(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	h := Hash(b)
	return &h, nil
}
func sameHash(a, b *string) bool { return a == nil && b == nil || a != nil && b != nil && *a == *b }

// WriteFiles 调用方必须持有工作区锁；日志先于目标文件持久化。
func WriteFiles(root string, files map[string][]byte) error { return writeFiles(root, files, nil) }
func writeFiles(root string, files map[string][]byte, hook func(string, int) error) error {
	paths := make([]string, 0, len(files))
	for path := range files {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	if len(paths) == 0 {
		return nil
	}
	op := operation{Version: 1, Files: []operationFile{}}
	for _, path := range paths {
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		target, err := targetPath(root, rel)
		if err != nil {
			return err
		}
		old, err := fileHash(target)
		if err != nil {
			return err
		}
		op.Files = append(op.Files, operationFile{Path: rel, OldHash: old, NewHash: Hash(files[path]), Data: files[path]})
	}
	b, err := json.Marshal(op)
	if err != nil {
		return err
	}
	if err = atomicWrite(operationPath(root), b); err != nil {
		return err
	}
	if hook != nil {
		if err = hook("journal", 0); err != nil {
			return err
		}
	}
	return recoverOperation(root, hook)
}
func recoverOperation(root string, hook func(string, int) error) error {
	path := operationPath(root)
	b, err := safeRead(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var op operation
	if err = json.Unmarshal(b, &op); err != nil || op.Version != 1 || len(op.Files) == 0 {
		return fmt.Errorf("invalid operation journal; manual recovery required")
	}
	seen := map[string]bool{}
	// 先检查全部目标，冲突时不继续写入任何文件。
	for _, entry := range op.Files {
		target, e := targetPath(root, entry.Path)
		if e != nil {
			return fmt.Errorf("operation recovery: %w", e)
		}
		if seen[entry.Path] || Hash(entry.Data) != entry.NewHash {
			return fmt.Errorf("invalid operation journal; manual recovery required")
		}
		seen[entry.Path] = true
		current, e := fileHash(target)
		if e != nil {
			return e
		}
		newHash := entry.NewHash
		if !sameHash(current, entry.OldHash) && !sameHash(current, &newHash) {
			return fmt.Errorf("operation recovery conflict: %s", entry.Path)
		}
	}
	for i, entry := range op.Files {
		target, _ := targetPath(root, entry.Path)
		current, e := fileHash(target)
		if e != nil {
			return e
		}
		newHash := entry.NewHash
		if !sameHash(current, &newHash) {
			if e = atomicWrite(target, entry.Data); e != nil {
				return e
			}
		}
		if hook != nil {
			if e = hook("file", i); e != nil {
				return e
			}
		}
	}
	if hook != nil {
		if err = hook("before-cleanup", len(op.Files)); err != nil {
			return err
		}
	}
	if err = os.Remove(path); err != nil {
		return err
	}
	return syncDir(filepath.Dir(path))
}
