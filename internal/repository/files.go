package repository

// File based workspace persistence.  No runtime data is kept outside the
// workspace definition files (locks and the recovery journal are temporary).

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
	"mpcm/internal/domain"
)

type FileSession struct{ lock *Lock }

func OpenFileSession(ctx context.Context, root string) (*FileSession, error) {
	l, err := Acquire(ctx, root)
	if err != nil {
		return nil, err
	}
	if err := recoverOperation(root, nil); err != nil {
		_ = l.Close()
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
	return filepath.Join(root, ".project", "iterations", module, "task-"+id+".yaml")
}
func ModuleDir(root, module string) string {
	return filepath.Join(root, ".project", "iterations", module)
}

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
	if t.SchemaVersion != 1 || t.ModuleID != module || t.ID != id || t.State.Version < 1 || !validStatus(t.State.Status) {
		return t, nil, fmt.Errorf("invalid task file %s", id)
	}
	if _, err := time.Parse(time.RFC3339Nano, t.State.UpdatedAt); err != nil {
		return t, nil, fmt.Errorf("invalid task timestamp for %s", id)
	}
	// 使用与导入相同的校验规则，避免独立文件绕过任务定义校验。
	var node yaml.Node
	if err := yaml.Unmarshal(b, &node); err != nil {
		return t, nil, err
	}
	mapping := node.Content[0]
	filtered := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	for i := 0; i < len(mapping.Content); i += 2 {
		key := mapping.Content[i].Value
		if key != "schemaVersion" && key != "iterationId" && key != "state" {
			filtered.Content = append(filtered.Content, mapping.Content[i], mapping.Content[i+1])
		}
	}
	wrapper := struct {
		SchemaVersion int          `yaml:"schemaVersion"`
		ModuleID      string       `yaml:"iterationId"`
		Tasks         []*yaml.Node `yaml:"tasks"`
	}{1, module, []*yaml.Node{filtered}}
	data, err := yaml.Marshal(wrapper)
	if err != nil {
		return t, nil, err
	}
	if _, err = domain.ParseTasks(data); err != nil {
		return t, nil, fmt.Errorf("invalid task file %s: %w", id, err)
	}
	return t, b, nil
}

type TaskIndexItem struct {
	ID    string `yaml:"id"`
	Title string `yaml:"title"`
}
type TaskIndex struct {
	SchemaVersion int             `yaml:"schemaVersion"`
	ModuleID      string          `yaml:"iterationId"`
	Tasks         []TaskIndexItem `yaml:"tasks"`
}

var indexID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`)

func ReadModuleTasks(root, module string) ([]domain.StoredTask, error) {
	idx, err := safeRead(filepath.Join(ModuleDir(root, module), "tasks.yaml"))
	if err != nil {
		if os.IsNotExist(err) {
			return nil, fmt.Errorf("task index missing; legacy workspaces require backup and reinitialization; no files were changed: %w", err)
		}
		return nil, err
	}
	var tf TaskIndex
	if err := strictYAML(idx, &tf); err != nil {
		return nil, fmt.Errorf("invalid task index (legacy workspaces require backup and reinitialization; no files were changed): %w", err)
	}
	if tf.SchemaVersion != 1 || !indexID.MatchString(tf.ModuleID) || tf.Tasks == nil {
		return nil, fmt.Errorf("invalid task index schema")
	}
	for _, item := range tf.Tasks {
		if !indexID.MatchString(item.ID) || strings.TrimSpace(item.Title) == "" {
			return nil, fmt.Errorf("invalid task index entry")
		}
	}
	if tf.ModuleID != module {
		return nil, fmt.Errorf("iteration index mismatch")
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
	seen := map[string]bool{}
	for _, m := range p.Modules {
		ts, e := ReadModuleTasks(root, m.ID)
		if e != nil {
			return nil, e
		}
		for _, t := range ts {
			if seen[t.ID] {
				return nil, fmt.Errorf("duplicate task ID across iterations: %s", t.ID)
			}
			seen[t.ID] = true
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
	if err := replaceFile(name, path); err != nil {
		return err
	}
	return syncDir(filepath.Dir(path))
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
	var extra any
	if err := d.Decode(&extra); err != io.EOF {
		return fmt.Errorf("multiple YAML documents are not allowed")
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
