package application

import (
	"bytes"
	"context"
	"fmt"
	"path/filepath"
	"time"

	"gopkg.in/yaml.v3"
	pcmcontext "mpcm/internal/context"
	"mpcm/internal/domain"
	"mpcm/internal/repository"
)

// ApplyIterationPlan 原子提交 Agent 生成的设计和任务；已有任务仅允许调整设计引用。
func ApplyIterationPlan(ctx context.Context, root, id string, design, tasks []byte, expectedDesign, expectedTasks string) error {
	if len(design) > domain.MaxInputBytes {
		return fmt.Errorf("design file too large")
	}
	tf, err := domain.ParseTasks(tasks)
	if err != nil {
		return err
	}
	if tf.ModuleID != id {
		return fmt.Errorf("iteration id mismatch")
	}
	sections, err := pcmcontext.Sections(design)
	if err != nil {
		return err
	}
	s, err := repository.OpenFileSession(ctx, root)
	if err != nil {
		return err
	}
	defer s.Close()
	hashes, _, err := moduleHashes(root, id)
	if err != nil {
		return err
	}
	if hashes.DesignHash != expectedDesign || hashes.TasksHash != expectedTasks {
		return ErrConflict
	}
	all, err := repository.AllTasks(root)
	if err != nil {
		return err
	}
	existing := map[string]domain.StoredTask{}
	other := map[string]bool{}
	allIDs := map[string]bool{}
	for _, t := range all {
		allIDs[t.ID] = true
		if t.ModuleID == id {
			existing[t.ID] = t
		} else {
			other[t.ID] = true
		}
	}
	newIDs := map[string]bool{}
	for _, t := range tf.Tasks {
		if other[t.ID] {
			return fmt.Errorf("task ID already exists: %s", t.ID)
		}
		newIDs[t.ID] = true
		allIDs[t.ID] = true
	}
	for id := range existing {
		if !newIDs[id] {
			return fmt.Errorf("plan must preserve existing task %s", id)
		}
	}
	localSections := map[string]bool{}
	for _, section := range sections {
		localSections[section.ID] = true
	}
	files := map[string][]byte{filepath.Join(repository.ModuleDir(root, id), "design.md"): design}
	index := repository.TaskIndex{SchemaVersion: 1, ModuleID: id, Tasks: []repository.TaskIndexItem{}}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	for _, t := range tf.Tasks {
		st, ok := existing[t.ID]
		if ok {
			oldTask := st.Task
			oldTask.DesignRefs = t.DesignRefs
			a, _ := yaml.Marshal(oldTask)
			b, _ := yaml.Marshal(t)
			if !bytes.Equal(a, b) {
				return fmt.Errorf("plan may only change design references for existing task %s", t.ID)
			}
		} else {
			st = domain.StoredTask{SchemaVersion: 1, ModuleID: id, State: domain.TaskState{Status: "pending", Version: 1, UpdatedAt: now}}
		}
		if t.ParentID != "" && !newIDs[t.ParentID] {
			return fmt.Errorf("parent task missing from iteration: %s", t.ParentID)
		}
		for _, d := range t.Dependencies {
			if !allIDs[d] {
				return fmt.Errorf("unresolved task dependency %s", d)
			}
		}
		for _, r := range t.DesignRefs {
			if r.Module == id {
				if !localSections[r.Section] {
					return fmt.Errorf("unresolved design reference %s/%s", id, r.Section)
				}
			} else {
				raw, e := repository.ReadDesignFile(root, r.Module)
				if e != nil {
					return e
				}
				ss, e := pcmcontext.Sections(raw)
				if e != nil {
					return e
				}
				found := false
				for _, sec := range ss {
					if sec.ID == r.Section {
						found = true
					}
				}
				if !found {
					return fmt.Errorf("unresolved design reference %s/%s", r.Module, r.Section)
				}
			}
		}
		st.Task = t
		b, e := yaml.Marshal(st)
		if e != nil {
			return e
		}
		files[repository.TaskPath(root, id, t.ID)] = b
		index.Tasks = append(index.Tasks, repository.TaskIndexItem{ID: t.ID, Title: t.Title})
	}
	// 其他迭代的任务引用也必须继续有效。
	for _, t := range all {
		if t.ModuleID != id {
			for _, r := range t.DesignRefs {
				if r.Module == id && !localSections[r.Section] {
					return fmt.Errorf("unresolved design reference %s/%s", id, r.Section)
				}
			}
		}
	}
	b, err := yaml.Marshal(index)
	if err != nil {
		return err
	}
	files[filepath.Join(repository.ModuleDir(root, id), "tasks.yaml")] = b
	return repository.WriteFiles(root, files)
}
