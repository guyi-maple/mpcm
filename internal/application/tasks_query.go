package application

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	pcmcontext "mpcm/internal/context"
	"mpcm/internal/domain"
	"mpcm/internal/repository"
	"sort"
	"strings"
)

type TaskSummary struct {
	ID      string `json:"id"`
	Module  string `json:"iteration"`
	Title   string `json:"title"`
	Status  string `json:"status"`
	Version int    `json:"version"`
	Ready   bool   `json:"ready"`
}
type TaskPage struct {
	Items      []TaskSummary `json:"items"`
	NextCursor *string       `json:"nextCursor"`
}
type TaskDetail struct {
	Task    domain.Task      `json:"task"`
	Module  string           `json:"iteration"`
	Status  string           `json:"status"`
	Version int              `json:"version"`
	State   domain.TaskState `json:"state"`
}
type ModuleStatus struct {
	ID        string `json:"id"`
	Total     int    `json:"total"`
	Completed int    `json:"completed"`
	Ready     int    `json:"ready"`
}
type StatusSummary struct {
	Total     int            `json:"total"`
	Completed int            `json:"completed"`
	Pending   int            `json:"pending"`
	Running   int            `json:"running"`
	Review    int            `json:"review"`
	Blocked   int            `json:"blocked"`
	Failed    int            `json:"failed"`
	Modules   []ModuleStatus `json:"iterations"`
}

func ready(t domain.StoredTask, all map[string]domain.StoredTask, sections map[string]bool) bool {
	if t.State.Status != "pending" {
		return false
	}
	for _, d := range t.Dependencies {
		x, ok := all[d]
		if !ok || x.State.Status != "completed" {
			return false
		}
	}
	for _, r := range t.DesignRefs {
		if !sections[r.Module+"/"+r.Section] {
			return false
		}
	}
	return true
}
func load(root string) ([]domain.StoredTask, map[string]bool, error) {
	all, e := repository.AllTasks(root)
	if e != nil {
		return nil, nil, e
	}
	sec := map[string]bool{}
	p, _, e := repository.ReadProject(root)
	if e != nil {
		return nil, nil, e
	}
	for _, m := range p.Modules {
		b, e := repository.ReadDesignFile(root, m.ID)
		if e != nil {
			return nil, nil, e
		}
		ss, e := pcmcontext.Sections(b)
		if e != nil {
			return nil, nil, e
		}
		for _, s := range ss {
			sec[m.ID+"/"+s.ID] = true
		}
	}
	return all, sec, nil
}
func ListTasks(ctx context.Context, root, module, status string, limit int, cursor string) (TaskPage, error) {
	if limit < 1 || limit > 200 {
		return TaskPage{}, fmt.Errorf("invalid limit")
	}
	s, e := repository.OpenFileSession(ctx, root)
	if e != nil {
		return TaskPage{}, e
	}
	defer s.Close()
	all, sec, e := load(root)
	if e != nil {
		return TaskPage{}, e
	}
	m := map[string]domain.StoredTask{}
	for _, t := range all {
		m[t.ID] = t
	}
	items := []TaskSummary{}
	for _, t := range all {
		if (module == "" || t.ModuleID == module) && (status == "" || t.State.Status == status) {
			items = append(items, TaskSummary{t.ID, t.ModuleID, t.Title, t.State.Status, t.State.Version, ready(t, m, sec)})
		}
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].Module == items[j].Module {
			return items[i].ID < items[j].ID
		}
		return items[i].Module < items[j].Module
	})
	start := 0
	if cursor != "" {
		b, x := base64.RawURLEncoding.DecodeString(cursor)
		if x != nil {
			return TaskPage{}, fmt.Errorf("invalid cursor")
		}
		var c string
		if json.Unmarshal(b, &c) != nil {
			return TaskPage{}, fmt.Errorf("invalid cursor")
		}
		parts := strings.Split(c, "/")
		if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
			return TaskPage{}, fmt.Errorf("invalid cursor")
		}
		for start < len(items) && (items[start].Module < parts[0] || (items[start].Module == parts[0] && items[start].ID <= parts[1])) {
			start++
		}
	}
	out := TaskPage{Items: items[start:]}
	if len(out.Items) > limit {
		out.Items = out.Items[:limit]
		b, _ := json.Marshal(out.Items[len(out.Items)-1].Module + "/" + out.Items[len(out.Items)-1].ID)
		v := base64.RawURLEncoding.EncodeToString(b)
		out.NextCursor = &v
	}
	return out, nil
}
func GetTask(ctx context.Context, root, id string) (TaskDetail, error) {
	s, e := repository.OpenFileSession(ctx, root)
	if e != nil {
		return TaskDetail{}, e
	}
	defer s.Close()
	all, e := repository.AllTasks(root)
	if e != nil {
		return TaskDetail{}, e
	}
	for _, t := range all {
		if t.ID == id {
			return TaskDetail{t.Task, t.ModuleID, t.State.Status, t.State.Version, t.State}, nil
		}
	}
	return TaskDetail{}, fmt.Errorf("task not found: %s", id)
}
func Status(ctx context.Context, root string) (StatusSummary, error) {
	s, e := repository.OpenFileSession(ctx, root)
	if e != nil {
		return StatusSummary{}, e
	}
	defer s.Close()
	all, sec, e := load(root)
	if e != nil {
		return StatusSummary{}, e
	}
	by := map[string]domain.StoredTask{}
	for _, t := range all {
		by[t.ID] = t
	}
	p, _, e := repository.ReadProject(root)
	if e != nil {
		return StatusSummary{}, e
	}
	out := StatusSummary{Modules: make([]ModuleStatus, len(p.Modules))}
	ix := map[string]int{}
	for i, m := range p.Modules {
		out.Modules[i].ID = m.ID
		ix[m.ID] = i
	}
	for _, t := range all {
		out.Total++
		x := &out.Modules[ix[t.ModuleID]]
		x.Total++
		if t.State.Status == "completed" {
			out.Completed++
			x.Completed++
		}
		if ready(t, by, sec) {
			x.Ready++
		}
		switch t.State.Status {
		case "pending":
			out.Pending++
		case "running":
			out.Running++
		case "review":
			out.Review++
		case "blocked":
			out.Blocked++
		case "failed":
			out.Failed++
		}
	}
	return out, nil
}
