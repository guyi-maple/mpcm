package application

import (
	"context"
	"errors"
	"fmt"
	"gopkg.in/yaml.v3"
	pcmcontext "mpcm/internal/context"
	"mpcm/internal/domain"
	"mpcm/internal/repository"
	"os"
	"path/filepath"
	"time"
)

func ImportModule(ctx context.Context, root, module string, design, tasks []byte) error {
	if len(design) > domain.MaxInputBytes {
		return fmt.Errorf("design file too large")
	}
	tf, err := domain.ParseTasks(tasks)
	if err != nil {
		return err
	}
	if tf.ModuleID != module {
		return fmt.Errorf("iteration id mismatch")
	}
	if _, err = pcmcontext.Sections(design); err != nil {
		return err
	}
	s, err := repository.OpenFileSession(ctx, root)
	if err != nil {
		return err
	}
	defer s.Close()
	p, _, err := repository.ReadProject(root)
	if err != nil {
		return err
	}
	found := false
	for _, m := range p.Modules {
		if m.ID == module {
			found = true
		}
	}
	if !found {
		return fmt.Errorf("iteration not found: %s", module)
	}
	dir := repository.ModuleDir(root, module)
	if _, e := os.Stat(dir); e == nil {
		return ErrExists
	} else if !errors.Is(e, os.ErrNotExist) {
		return e
	}
	// 已导入模块中不得复用任务 ID；未导入模块允许稍后创建。
	seen := map[string]bool{}
	for _, m := range p.Modules {
		if m.ID == module {
			continue
		}
		if _, e := os.Stat(repository.ModuleDir(root, m.ID)); os.IsNotExist(e) {
			continue
		} else if e != nil {
			return e
		}
		existing, e := repository.ReadModuleTasks(root, m.ID)
		if e != nil {
			return e
		}
		for _, t := range existing {
			seen[t.ID] = true
		}
	}
	index := repository.TaskIndex{SchemaVersion: 1, ModuleID: module, Tasks: []repository.TaskIndexItem{}}
	for _, t := range tf.Tasks {
		if seen[t.ID] {
			return fmt.Errorf("duplicate task ID across iterations: %s", t.ID)
		}
		index.Tasks = append(index.Tasks, repository.TaskIndexItem{ID: t.ID, Title: t.Title})
	}
	indexBytes, err := yaml.Marshal(index)
	if err != nil {
		return err
	}
	files := map[string][]byte{filepath.Join(dir, "design.md"): design, filepath.Join(dir, "tasks.yaml"): indexBytes}
	for _, t := range tf.Tasks {
		st := domain.StoredTask{SchemaVersion: 1, ModuleID: module, Task: t, State: domain.TaskState{Status: "pending", Version: 1, UpdatedAt: time.Now().UTC().Format(time.RFC3339Nano)}}
		b, e := yaml.Marshal(st)
		if e != nil {
			return e
		}
		files[repository.TaskPath(root, module, t.ID)] = b
	}
	return repository.WriteFiles(root, files)
}
