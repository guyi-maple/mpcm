package application

import (
	"context"
	"fmt"
	"gopkg.in/yaml.v3"
	pcmcontext "mpcm/internal/context"
	"mpcm/internal/domain"
	"mpcm/internal/repository"
)

type TaskRefsUpdate struct {
	ID   string
	Refs []domain.DesignRef
}

// SetTaskRefsBatch 原子修改本地章节关联，不触碰远端描述或任务状态。
func SetTaskRefsBatch(ctx context.Context, root string, updates []TaskRefsUpdate) error {
	if len(updates) == 0 {
		return fmt.Errorf("reference updates must not be empty")
	}
	lock, err := repository.OpenFileSession(ctx, root)
	if err != nil {
		return err
	}
	defer lock.Close()
	project, _, err := repository.ReadProject(root)
	if err != nil {
		return err
	}
	iterations := map[string]bool{}
	for _, it := range project.Modules {
		iterations[it.ID] = true
	}
	all, err := repository.AllTasks(root)
	if err != nil {
		return err
	}
	tasks := map[string]domain.StoredTask{}
	for _, t := range all {
		tasks[t.ID] = t
	}
	seenTasks := map[string]bool{}
	files := map[string][]byte{}
	for _, update := range updates {
		if update.Refs == nil || seenTasks[update.ID] {
			return fmt.Errorf("invalid or duplicate reference update: %s", update.ID)
		}
		seenTasks[update.ID] = true
		task, ok := tasks[update.ID]
		if !ok {
			return fmt.Errorf("task not found: %s; synchronize iteration first", update.ID)
		}
		seen := map[domain.DesignRef]bool{}
		for _, ref := range update.Refs {
			if !iterations[ref.Module] {
				return fmt.Errorf("unknown iteration: %s", ref.Module)
			}
			if seen[ref] {
				return fmt.Errorf("duplicate design reference")
			}
			seen[ref] = true
			raw, e := repository.ReadDesignFile(root, ref.Module)
			if e != nil {
				return e
			}
			sections, e := pcmcontext.Sections(raw)
			if e != nil {
				return e
			}
			found := false
			for _, sec := range sections {
				if sec.ID == ref.Section {
					found = true
					break
				}
			}
			if !found {
				return fmt.Errorf("design section not found: %s/%s", ref.Module, ref.Section)
			}
		}
		task.DesignRefs = update.Refs
		b, e := yaml.Marshal(task)
		if e != nil {
			return e
		}
		files[repository.TaskPath(root, task.ModuleID, task.ID)] = b
	}
	return repository.WriteFiles(root, files)
}
func SetTaskRefs(ctx context.Context, root, id string, refs []domain.DesignRef) error {
	return SetTaskRefsBatch(ctx, root, []TaskRefsUpdate{{ID: id, Refs: refs}})
}
