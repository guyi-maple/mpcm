package filestorage

import (
	"context"
	"fmt"
	"sort"

	"mpcm/internal/core"
)

// 任务快照与迭代成员关系写入同一文件，避免只保存其中一项。
func (p Provider) PutTaskData(ctx context.Context, iteration, namespace string, task core.Task) error {
	if err := core.ValidateTaskShape(task); err != nil {
		return err
	}
	if _, err := p.IterationDesignStore(ctx, iteration); err != nil {
		return err
	}
	_, err := p.memberships(ctx, &membership{IterationID: iteration, Namespace: namespace, TaskID: task.ID, Task: &task})
	return err
}
func (p Provider) ListTaskData(ctx context.Context, iteration, namespace string) ([]core.Task, error) {
	if _, err := p.IterationDesignStore(ctx, iteration); err != nil {
		return nil, err
	}
	entries, err := p.memberships(ctx, nil)
	if err != nil {
		return nil, err
	}
	tasks := []core.Task{}
	for _, entry := range entries {
		if entry.IterationID != iteration || entry.Namespace != namespace {
			continue
		}
		if entry.Task == nil {
			return nil, fmt.Errorf("local task %q has no snapshot; synchronize tasks", entry.TaskID)
		}
		tasks = append(tasks, *entry.Task)
	}
	sort.Slice(tasks, func(i, j int) bool { return tasks[i].ID < tasks[j].ID })
	return tasks, nil
}
func (p Provider) GetTaskData(ctx context.Context, iteration, namespace, id string) (core.Task, error) {
	tasks, err := p.ListTaskData(ctx, iteration, namespace)
	if err != nil {
		return core.Task{}, err
	}
	for _, task := range tasks {
		if task.ID == id {
			return task, nil
		}
	}
	return core.Task{}, fmt.Errorf("local task %q not found; synchronize tasks", id)
}
