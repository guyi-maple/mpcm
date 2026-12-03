package application

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"time"

	"gopkg.in/yaml.v3"
	"mpcm/internal/domain"
	"mpcm/internal/provider/ones"
	"mpcm/internal/repository"
)

type IterationBinding struct {
	Provider    string `yaml:"provider"`
	ProjectID   string `yaml:"projectId"`
	IterationID string `yaml:"iterationId"`
}

// ReadIterationBinding 从已存在的迭代目录读取关联，不接受路径形式的 ID。
func ReadIterationBinding(ctx context.Context, root, id string) (IterationBinding, error) {
	var b IterationBinding
	s, err := repository.OpenFileSession(ctx, root)
	if err != nil {
		return b, err
	}
	defer s.Close()
	p, _, err := repository.ReadProject(root)
	if err != nil {
		return b, err
	}
	found := false
	for _, m := range p.Modules {
		if m.ID == id {
			found = true
			break
		}
	}
	if !found {
		return b, fmt.Errorf("iteration not found")
	}
	data, err := os.ReadFile(filepath.Join(repository.ModuleDir(root, id), "provider.yaml"))
	if err != nil {
		return b, err
	}
	if err = yaml.Unmarshal(data, &b); err != nil {
		return b, err
	}
	if b.Provider != "ones.cn" || b.ProjectID == "" || b.IterationID == "" {
		return b, fmt.Errorf("invalid iteration binding")
	}
	return b, nil
}

// ImportRemoteTasks 以最近一次远端快照进行三方合并，保留本地状态和扩展定义。
// 远端已删除的任务保留在本地，避免删除历史和依赖。
func ImportRemoteTasks(ctx context.Context, root, id string, remote []ones.SprintTask) error {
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
		if m.ID == id {
			found = true
			break
		}
	}
	if !found {
		return fmt.Errorf("iteration not found")
	}
	existing, err := repository.ReadModuleTasks(root, id)
	if err != nil {
		return err
	}
	all, err := repository.AllTasks(root)
	if err != nil {
		return err
	}
	current := map[string]domain.StoredTask{}
	for _, t := range existing {
		current[t.ID] = t
	}
	occupied := map[string]bool{}
	for _, t := range all {
		if t.ModuleID != id {
			occupied[t.ID] = true
		}
	}
	snapshotPath := filepath.Join(repository.ModuleDir(root, id), "ones-tasks.yaml")
	var snapshot struct {
		Tasks []ones.SprintTask `yaml:"tasks"`
	}
	if raw, e := os.ReadFile(snapshotPath); e == nil {
		if e = yaml.Unmarshal(raw, &snapshot); e != nil {
			return e
		}
	} else if !os.IsNotExist(e) {
		return e
	}
	previous := map[string]ones.SprintTask{}
	for _, t := range snapshot.Tasks {
		previous[t.ID] = t
	}
	normalize := func(s string) string {
		if s == "" {
			return "（ONES 任务描述为空）"
		}
		return s
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	remoteIDs := map[string]bool{}
	for _, r := range remote {
		if remoteIDs[r.ID] {
			return fmt.Errorf("duplicate ONES task ID: %s", r.ID)
		}
		remoteIDs[r.ID] = true
	}
	for _, r := range remote {
		if occupied[r.ID] {
			return fmt.Errorf("task ID already exists in another iteration: %s", r.ID)
		}
		old, ok := current[r.ID]
		if !ok {
			old = domain.StoredTask{SchemaVersion: 1, ModuleID: id, Task: domain.Task{ID: r.ID, DesignRefs: []domain.DesignRef{}, AcceptanceCriteria: []string{}}, State: domain.TaskState{Status: "pending", Version: 1, UpdatedAt: now}}
		} else {
			prior, tracked := previous[r.ID]
			if !tracked {
				prior = ones.SprintTask{ID: r.ID, Title: r.Title, Description: r.Description, ParentID: r.ParentID}
			}
			localParent := old.ParentID
			if localParent == "" {
				localParent = old.RemoteParentID
			}
			if r.DependenciesKnown {
				if prior.DependenciesKnown {
					if !slices.Equal(old.Dependencies, prior.Dependencies) && !slices.Equal(old.Dependencies, r.Dependencies) {
						return fmt.Errorf("local task %s dependencies conflict with ONES changes", r.ID)
					}
				} else if len(old.Dependencies) > 0 && !slices.Equal(old.Dependencies, r.Dependencies) {
					return fmt.Errorf("local task %s dependencies have no remote baseline", r.ID)
				}
			}
			if (old.Title != prior.Title && old.Title != r.Title) || (old.Description != normalize(prior.Description) && old.Description != normalize(r.Description)) || (localParent != prior.ParentID && localParent != r.ParentID) {
				return fmt.Errorf("local task %s conflicts with ONES changes", r.ID)
			}
		}
		old.Title = r.Title
		old.Description = normalize(r.Description)
		if r.DependenciesKnown {
			old.Dependencies = append([]string{}, r.Dependencies...)
		}
		old.ParentID = ""
		old.RemoteParentID = ""
		if r.ParentID != "" {
			if remoteIDs[r.ParentID] {
				old.ParentID = r.ParentID
			} else if _, ok := current[r.ParentID]; ok {
				old.ParentID = r.ParentID
			} else {
				old.RemoteParentID = r.ParentID
			}
		}
		current[r.ID] = old
	}
	tf := domain.TaskFile{SchemaVersion: 1, ModuleID: id, Tasks: []domain.Task{}}
	ids := make([]string, 0, len(current))
	for taskID := range current {
		ids = append(ids, taskID)
	}
	sort.Strings(ids)
	for _, taskID := range ids {
		tf.Tasks = append(tf.Tasks, current[taskID].Task)
	}
	raw, err := yaml.Marshal(tf)
	if err != nil {
		return err
	}
	parsed, err := domain.ParseTasks(raw)
	if err != nil {
		return err
	}
	present := map[string]bool{}
	for _, t := range parsed.Tasks {
		present[t.ID] = true
	}
	for _, t := range parsed.Tasks {
		if t.ParentID != "" && !present[t.ParentID] {
			return fmt.Errorf("parent %s of task %s is outside the iteration", t.ParentID, t.ID)
		}
	}
	index := repository.TaskIndex{SchemaVersion: 1, ModuleID: id, Tasks: []repository.TaskIndexItem{}}
	files := map[string][]byte{}
	for _, t := range parsed.Tasks {
		st := current[t.ID]
		st.Task = t
		index.Tasks = append(index.Tasks, repository.TaskIndexItem{ID: t.ID, Title: t.Title})
		b, e := yaml.Marshal(st)
		if e != nil {
			return e
		}
		files[repository.TaskPath(root, id, t.ID)] = b
	}
	b, err := yaml.Marshal(index)
	if err != nil {
		return err
	}
	files[filepath.Join(repository.ModuleDir(root, id), "tasks.yaml")] = b
	b, err = yaml.Marshal(struct {
		Tasks []ones.SprintTask `yaml:"tasks"`
	}{remote})
	if err != nil {
		return err
	}
	files[snapshotPath] = b
	return repository.WriteFiles(root, files)
}
