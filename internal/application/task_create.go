package application

import (
	"context"
	"fmt"
	"path/filepath"
	"time"

	"gopkg.in/yaml.v3"
	"mpcm/internal/domain"
	"mpcm/internal/repository"
)

// CreateTask 原子创建任务及索引；父任务必须属于当前迭代。
func CreateTask(ctx context.Context, root, iteration string, task domain.Task) error {
	file := domain.TaskFile{SchemaVersion: 1, ModuleID: iteration, Tasks: []domain.Task{task}}
	raw, err := yaml.Marshal(file)
	if err != nil {
		return err
	}
	parsed, err := domain.ParseTasks(raw)
	if err != nil {
		return err
	}
	task = parsed.Tasks[0]
	lock, err := repository.OpenFileSession(ctx, root)
	if err != nil {
		return err
	}
	defer lock.Close()
	project, _, err := repository.ReadProject(root)
	if err != nil {
		return err
	}
	exists := false
	for _, item := range project.Modules {
		if item.ID == iteration {
			exists = true
			break
		}
	}
	if !exists {
		return fmt.Errorf("iteration not found: %s", iteration)
	}
	all, err := repository.AllTasks(root)
	if err != nil {
		return err
	}
	foundIteration := false
	for _, t := range all {
		if t.ID == task.ID {
			return fmt.Errorf("task already exists: %s", task.ID)
		}
		if t.ID == task.ParentID && t.ModuleID == iteration {
			foundIteration = true
		}
	}
	if task.ParentID != "" && !foundIteration {
		return fmt.Errorf("parent task not found in iteration")
	}
	existing, err := repository.ReadModuleTasks(root, iteration)
	if err != nil {
		return err
	}
	index := repository.TaskIndex{SchemaVersion: 1, ModuleID: iteration, Tasks: []repository.TaskIndexItem{}}
	for _, v := range existing {
		index.Tasks = append(index.Tasks, repository.TaskIndexItem{ID: v.ID, Title: v.Title})
	}
	index.Tasks = append(index.Tasks, repository.TaskIndexItem{ID: task.ID, Title: task.Title})
	b, err := yaml.Marshal(index)
	if err != nil {
		return err
	}
	record := domain.StoredTask{SchemaVersion: 1, ModuleID: iteration, Task: task, State: domain.TaskState{Status: "pending", Version: 1, UpdatedAt: time.Now().UTC().Format(time.RFC3339Nano)}}
	entry, err := yaml.Marshal(record)
	if err != nil {
		return err
	}
	return repository.WriteFiles(root, map[string][]byte{filepath.Join(repository.ModuleDir(root, iteration), "tasks.yaml"): b, repository.TaskPath(root, iteration, task.ID): entry})
}
