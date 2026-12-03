package application

import (
	"context"
	"fmt"
	"mpcm/internal/repository"
)

// AddTaskDependency 在锁内校验完整依赖图，拒绝产生循环。
func AddTaskDependency(ctx context.Context, root, id, dependency string) ([]string, error) {
	lock, err := repository.OpenFileSession(ctx, root)
	if err != nil {
		return nil, err
	}
	defer lock.Close()
	all, err := repository.AllTasks(root)
	if err != nil {
		return nil, err
	}
	tasks := taskMap(all)
	task, ok := tasks[id]
	if !ok {
		return nil, fmt.Errorf("task not found: %s", id)
	}
	if _, ok = tasks[dependency]; !ok {
		return nil, fmt.Errorf("task not found: %s", dependency)
	}
	for _, d := range task.Dependencies {
		if d == dependency {
			return task.Dependencies, nil
		}
	}
	seen := map[string]bool{}
	var visit func(string) error
	visit = func(current string) error {
		if current == id {
			return fmt.Errorf("dependency would create a cycle")
		}
		if seen[current] {
			return nil
		}
		seen[current] = true
		t, ok := tasks[current]
		if !ok {
			return fmt.Errorf("unresolved dependency: %s", current)
		}
		for _, next := range t.Dependencies {
			if err := visit(next); err != nil {
				return err
			}
		}
		return nil
	}
	if err = visit(dependency); err != nil {
		return nil, err
	}
	task.Dependencies = append(task.Dependencies, dependency)
	if err = repository.WriteTask(root, task); err != nil {
		return nil, err
	}
	return task.Dependencies, nil
}
