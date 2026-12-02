package repository

// File based workspace persistence.  No runtime data is kept outside the
// workspace definition files (locks and the recovery journal are temporary).

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
	"mpcm/internal/domain"
)

type FileSession struct{ lock *Lock }

func OpenFileSession(ctx context.Context, root string) (*FileSession, error) {
	l, err := Acquire(ctx, root)
	if err != nil {
		return nil, err
	}
	return &FileSession{lock: l}, nil
}
func (s *FileSession) Close() error { return s.lock.Close() }

func Hash(data []byte) string { h := sha256.Sum256(data); return hex.EncodeToString(h[:]) }
func safePath(root, rel string) (string, error) {
	if rel == "" || filepath.IsAbs(rel) || filepath.Clean(rel) != rel || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("unsafe path: %q", rel)
	}
	p := root
	for _, part := range strings.Split(rel, string(filepath.Separator)) {
		p = filepath.Join(p, part)
		if info, err := os.Lstat(p); err == nil && info.Mode()&os.ModeSymlink != 0 {
			return "", fmt.Errorf("symlink in path: %s", rel)
		} else if err != nil && !os.IsNotExist(err) {
			return "", err
		}
	}
	return p, nil
}
func TaskPath(root, module, id string) string {
	return filepath.Join(root, ".project", "modules", module, "task-"+id+".yaml")
}
func ModuleDir(root, module string) string { return filepath.Join(root, ".project", "modules", module) }

func ReadProject(root string) (domain.Project, []byte, error) {
	b, err := safeRead(filepath.Join(root, ".project", "project.yaml"))
	if err != nil {
		return domain.Project{}, nil, err
	}
	p, err := domain.ParseProject(b)
	return p, b, err
}
func ReadTask(root, module, id string) (domain.StoredTask, []byte, error) {
	var t domain.StoredTask
	b, err := safeRead(TaskPath(root, module, id))
	if err != nil {
		return t, nil, err
	}
	if err = strictYAML(b, &t); err != nil {
		return t, nil, err
	}
	if t.SchemaVersion != 1 || t.ModuleID != module || t.ID != id || t.State.Version < 1 || !validStatus(t.State.Status) || t.State.UpdatedAt == "" {
		return t, nil, fmt.Errorf("invalid task file %s", id)
	}
	return t, b, nil
}
func ReadModuleTasks(root, module string) ([]domain.StoredTask, error) {
	idx, err := safeRead(filepath.Join(ModuleDir(root, module), "tasks.yaml"))
	if err != nil {
		return nil, err
	}
	tf, err := domain.ParseTasks(idx)
	if err != nil {
		return nil, err
	}
	if tf.ModuleID != module {
		return nil, fmt.Errorf("module index mismatch")
	}
	all := make([]domain.StoredTask, 0, len(tf.Tasks))
	seen := map[string]bool{}
	for _, item := range tf.Tasks {
		t, _, e := ReadTask(root, module, item.ID)
		if e != nil {
			return nil, e
		}
		if t.Title != item.Title || seen[t.ID] {
			return nil, fmt.Errorf("task index mismatch for %s", item.ID)
		}
		seen[t.ID] = true
		all = append(all, t)
	}
	files, err := os.ReadDir(ModuleDir(root, module))
	if err != nil {
		return nil, err
	}
	for _, f := range files {
		if strings.HasPrefix(f.Name(), "task-") && strings.HasSuffix(f.Name(), ".yaml") && !seen[strings.TrimSuffix(strings.TrimPrefix(f.Name(), "task-"), ".yaml")] {
			return nil, fmt.Errorf("task file absent from index: %s", f.Name())
		}
	}
	sort.Slice(all, func(i, j int) bool { return all[i].ID < all[j].ID })
	return all, nil
}
func ReadDesignFile(root, module string) ([]byte, error) {
	return safeRead(filepath.Join(ModuleDir(root, module), "design.md"))
}
func AllTasks(root string) ([]domain.StoredTask, error) {
	p, _, err := ReadProject(root)
	if err != nil {
		return nil, err
	}
	var all []domain.StoredTask
	for _, m := range p.Modules {
		ts, e := ReadModuleTasks(root, m.ID)
		if e != nil {
			return nil, e
		}
		all = append(all, ts...)
	}
	return all, nil
}
func WriteTask(root string, t domain.StoredTask) error {
	b, err := yaml.Marshal(t)
	if err != nil {
		return err
	}
	return atomicWrite(TaskPath(root, t.ModuleID, t.ID), b)
}
func WriteFiles(files map[string][]byte) error {
	for path, data := range files {
		if err := atomicWrite(path, data); err != nil {
			return err
		}
	}
	return nil
}
func atomicWrite(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".pcm-*.tmp")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer os.Remove(name)
	if _, err = tmp.Write(data); err == nil {
		err = tmp.Sync()
	}
	if e := tmp.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	return os.Rename(name, path)
}
func safeRead(path string) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("invalid regular file: %s", path)
	}
	return os.ReadFile(path)
}
func strictYAML(data []byte, out any) error {
	var node yaml.Node
	if err := yaml.Unmarshal(data, &node); err != nil {
		return err
	}
	if err := domain.ValidateYAMLStructure(&node); err != nil {
		return err
	}
	d := yaml.NewDecoder(strings.NewReader(string(data)))
	d.KnownFields(true)
	if err := d.Decode(out); err != nil {
		return err
	}
	return nil
}
func validStatus(s string) bool {
	switch s {
	case "pending", "running", "review", "completed", "blocked", "failed":
		return true
	}
	return false
}
