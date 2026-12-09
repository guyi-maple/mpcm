// Package yamltask stores tasks in one local YAML file.
package yamltask

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/gofrs/flock"
	"gopkg.in/yaml.v3"
	"mpcm/internal/core"
)

type Provider struct{ Path string }

var _ core.TaskProvider = Provider{}

func (Provider) Hierarchy() core.TaskHierarchy { return core.TaskHierarchy{Known: true, MaxDepth: 2} }

func (p Provider) ListDirectChildren(ctx context.Context, parent string) ([]core.Task, error) {
	tasks, err := p.List(ctx)
	if err != nil {
		return nil, err
	}
	children := []core.Task{}
	for _, task := range tasks {
		if task.ParentID == parent {
			children = append(children, task)
		}
	}
	return children, nil
}

func (p Provider) SelfCheck(ctx context.Context) (core.TaskProviderCheck, error) {
	_, err := p.List(ctx)
	return core.TaskProviderCheck{Provider: "yaml", Issues: []string{}, Unverified: []string{}}, err
}

type task struct {
	Type              core.TaskType   `yaml:"type"`
	ID                string          `yaml:"id"`
	Title             string          `yaml:"title"`
	ParentID          string          `yaml:"parent_id,omitempty"`
	Description       string          `yaml:"description"`
	Status            core.TaskStatus `yaml:"status"`
	Version           string          `yaml:"version"`
	ArchivedIteration string          `yaml:"archived_iteration,omitempty"`
}
type document struct {
	Next  uint64 `yaml:"next_id"`
	Tasks []task `yaml:"tasks"`
}

func asCore(t task) core.Task {
	return core.Task{Type: t.Type, ID: t.ID, ParentID: t.ParentID, Title: t.Title, Description: t.Description, Status: t.Status, Version: t.Version}
}
func (p Provider) access(ctx context.Context, write bool, fn func(*document) error) error {
	if p.Path == "" {
		return errors.New("task YAML path is required")
	}
	if err := os.MkdirAll(filepath.Dir(p.Path), 0700); err != nil {
		return err
	}
	lock := flock.New(p.Path + ".lock")
	ok, err := lock.TryLockContext(ctx, 10*time.Millisecond)
	if err != nil {
		return err
	}
	if !ok {
		return errors.New("cannot lock task file")
	}
	defer lock.Unlock()
	d := document{Tasks: []task{}}
	b, err := os.ReadFile(p.Path)
	if err == nil {
		decoder := yaml.NewDecoder(bytes.NewReader(b))
		decoder.KnownFields(true)
		if err = decoder.Decode(&d); err != nil {
			return fmt.Errorf("parse task YAML: %w", err)
		}
		var extra interface{}
		if err = decoder.Decode(&extra); err != io.EOF {
			if err == nil {
				return errors.New("multiple YAML documents are not supported")
			}
			return fmt.Errorf("parse task YAML: %w", err)
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	seen := map[string]bool{}
	for _, t := range d.Tasks {
		if t.ID == "" || seen[t.ID] {
			return fmt.Errorf("invalid or duplicate task ID %q", t.ID)
		}
		seen[t.ID] = true
		if !core.ValidTaskStatus(t.Status) {
			return fmt.Errorf("task %q has invalid status %q", t.ID, t.Status)
		}
		if _, err := strconv.ParseUint(t.Version, 10, 64); err != nil {
			return fmt.Errorf("task %q has invalid version", t.ID)
		}
	}
	if err = fn(&d); err != nil {
		return err
	}
	if !write {
		return nil
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	b, err = yaml.Marshal(&d)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(p.Path), ".mpcm-tasks-*")
	if err != nil {
		return err
	}
	name := f.Name()
	defer os.Remove(name)
	if _, err = f.Write(b); err != nil {
		f.Close()
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	return os.Rename(name, p.Path)
}
func (p Provider) List(ctx context.Context) (out []core.Task, err error) {
	out = []core.Task{}
	err = p.access(ctx, false, func(d *document) error {
		for _, t := range d.Tasks {
			if t.ArchivedIteration != "" {
				continue
			}
			out = append(out, asCore(t))
		}
		return nil
	})
	return
}
func lookup(d *document, id string) (*task, error) {
	for i := range d.Tasks {
		if d.Tasks[i].ID == id {
			return &d.Tasks[i], nil
		}
	}
	return nil, fmt.Errorf("task %q not found", id)
}
func (p Provider) Get(ctx context.Context, id string) (out core.Task, err error) {
	err = p.access(ctx, false, func(d *document) error {
		t, e := lookup(d, id)
		if e != nil {
			return e
		}
		out = asCore(*t)
		return nil
	})
	return
}
func (p Provider) Create(ctx context.Context, v core.Task) (out core.Task, err error) {
	err = p.access(ctx, true, func(d *document) error {
		if v.ID != "" || v.Version != "" || v.Status != "" || v.Title == "" {
			return errors.New("title required; ID, version and status are assigned by provider")
		}
		if v.ParentID != "" {
			parent, err := lookup(d, v.ParentID)
			if err != nil {
				return core.NotApplied(err)
			}
			if parent.Type != core.TaskRequirement {
				return core.NotApplied(errors.New("parent must be a requirement"))
			}
			if parent.ArchivedIteration != "" {
				return core.NotApplied(errors.New("parent task is archived"))
			}
		}
		for {
			d.Next++
			if d.Next == 0 {
				return errors.New("task ID exhausted")
			}
			id := strconv.FormatUint(d.Next, 10)
			if _, e := lookup(d, id); e != nil {
				t := task{Type: v.Type, ID: id, ParentID: v.ParentID, Title: v.Title, Description: v.Description, Status: "todo", Version: "1"}
				d.Tasks = append(d.Tasks, t)
				out = asCore(t)
				return nil
			}
		}
	})
	return
}
func bump(t *task) error {
	n, err := strconv.ParseUint(t.Version, 10, 64)
	if err != nil || n == ^uint64(0) {
		return errors.New("task version exhausted or invalid")
	}
	t.Version = strconv.FormatUint(n+1, 10)
	return nil
}
func (p Provider) UpdateStatus(ctx context.Context, tr core.Transition) (out core.Task, err error) {
	err = p.access(ctx, true, func(d *document) error {
		t, e := lookup(d, tr.TaskID)
		if e != nil {
			return e
		}
		if t.ArchivedIteration != "" {
			return errors.New("task is archived")
		}
		if t.Version != tr.ExpectedVersion || t.Status != tr.From {
			return core.NotApplied(errors.New("version or status conflict"))
		}
		if !(tr.From == "todo" && tr.To == "doing" || tr.From == "doing" && tr.To == "done") {
			return core.NotApplied(errors.New("invalid status transition"))
		}
		if e = bump(t); e != nil {
			return e
		}
		t.Status = tr.To
		out = asCore(*t)
		return nil
	})
	return
}

// ArchiveTasks hides completed tasks from normal listings while preserving them.
func (p Provider) ArchiveTasks(ctx context.Context, iteration string, ids []string) error {
	if iteration == "" {
		return errors.New("iteration ID required")
	}
	return p.access(ctx, true, func(d *document) error {
		for _, id := range ids {
			t, err := lookup(d, id)
			if err != nil {
				return err
			}
			if t.Status != "done" {
				return fmt.Errorf("task %q is not complete", id)
			}
			if t.ArchivedIteration != "" && t.ArchivedIteration != iteration {
				return fmt.Errorf("task %q already archived in another iteration", id)
			}
		}
		for _, id := range ids {
			t, _ := lookup(d, id)
			t.ArchivedIteration = iteration
		}
		return nil
	})
}

var _ core.TaskArchiveProvider = Provider{}

func (p Provider) IsTaskComplete(ctx context.Context, id string) (bool, error) {
	t, err := p.Get(ctx, id)
	if err != nil {
		return false, err
	}
	return t.Status == "done", nil
}
