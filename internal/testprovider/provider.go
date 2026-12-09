// Package testprovider 提供仅用于验证工作流的本地测试替身。
package testprovider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"time"

	"github.com/gofrs/flock"
	"mpcm/internal/core"
	"mpcm/internal/filestorage"
	"mpcm/internal/gitcoordination"
)

type state struct {
	Next   int                  `json:"next"`
	Tasks  map[string]core.Task `json:"tasks"`
	Design core.Design          `json:"design"`
}
type store struct{ path string }
type tasks struct{ *store }

func (t tasks) ListDirectChildren(ctx context.Context, parent string) ([]core.Task, error) {
	all, err := t.List(ctx)
	if err != nil {
		return nil, err
	}
	children := []core.Task{}
	for _, item := range all {
		if item.ParentID == parent {
			children = append(children, item)
		}
	}
	return children, nil
}

func (t tasks) SelfCheck(ctx context.Context) (core.TaskProviderCheck, error) {
	_, err := t.List(ctx)
	return core.TaskProviderCheck{Provider: "test", Issues: []string{}, Unverified: []string{}}, err
}

func (tasks) Hierarchy() core.TaskHierarchy { return core.TaskHierarchy{Known: true} }

type designs struct{ *store }

// New initializes the test repository under a cross-process lock.
func New(path string) (core.Service, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return core.Service{}, err
	}
	lock := flock.New(path + ".init.lock")
	if err := lock.Lock(); err != nil {
		return core.Service{}, err
	}
	defer lock.Unlock()
	repo := path + ".git"
	if _, err := os.Stat(repo); os.IsNotExist(err) {
		if out, err := exec.Command("git", "init", "--bare", repo).CombinedOutput(); err != nil {
			return core.Service{}, fmt.Errorf("initialize test coordination repository: %w: %s", err, out)
		}
	} else if err != nil {
		return core.Service{}, err
	}
	if out, err := exec.Command("git", "--git-dir", repo, "rev-parse", "--git-dir").CombinedOutput(); err != nil {
		return core.Service{}, fmt.Errorf("invalid test coordination repository: %w: %s", err, out)
	}
	s := &store{path: path}
	return core.Service{Tasks: tasks{s}, Coordination: gitcoordination.Provider{Repo: repo}, Storage: filestorage.Provider{Dir: path + ".storage"}, TaskNamespace: "test:" + path}, nil
}
func (s *store) withState(ctx context.Context, write bool, fn func(*state) error) error {
	if err := os.MkdirAll(filepath.Dir(s.path), 0700); err != nil {
		return err
	}
	lock := flock.New(s.path + ".lock")
	ok, err := lock.TryLockContext(ctx, 10*time.Millisecond)
	if err != nil {
		return err
	}
	if !ok {
		return errors.New("cannot lock test state")
	}
	defer lock.Unlock()
	st := state{Tasks: map[string]core.Task{}}
	data, err := os.ReadFile(s.path)
	if err == nil {
		if err = json.Unmarshal(data, &st); err != nil {
			return fmt.Errorf("invalid test state: %w", err)
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	if st.Tasks == nil {
		st.Tasks = map[string]core.Task{}
	}
	if err = fn(&st); err != nil {
		return err
	}
	if !write {
		return nil
	}
	data, err = json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(s.path), ".mpcm-test-*")
	if err != nil {
		return err
	}
	name := f.Name()
	defer os.Remove(name)
	if _, err = f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	return os.Rename(name, s.path)
}
func (t tasks) List(c context.Context) (v []core.Task, err error) {
	v = []core.Task{}
	err = t.withState(c, false, func(s *state) error {
		for i := 1; i <= s.Next; i++ {
			if x, ok := s.Tasks[strconv.Itoa(i)]; ok {
				v = append(v, x)
			}
		}
		return nil
	})
	return
}
func (t tasks) Get(c context.Context, id string) (v core.Task, err error) {
	err = t.withState(c, false, func(s *state) error {
		var ok bool
		v, ok = s.Tasks[id]
		if !ok {
			return fmt.Errorf("task %q not found", id)
		}
		return nil
	})
	return
}
func (t tasks) Create(c context.Context, v core.Task) (core.Task, error) {
	err := t.withState(c, true, func(s *state) error {
		if v.ID != "" || v.Version != "" || v.Status != "" {
			return errors.New("id, version and status are assigned by test provider")
		}
		if v.ParentID != "" {
			if _, ok := s.Tasks[v.ParentID]; !ok {
				return core.NotApplied(fmt.Errorf("parent task %q not found", v.ParentID))
			}
		}
		s.Next++
		v.ID = strconv.Itoa(s.Next)
		v.Version = "1"
		v.Status = "todo"
		s.Tasks[v.ID] = v
		return nil
	})
	return v, err
}
func bump(t *core.Task) { n, _ := strconv.Atoi(t.Version); t.Version = strconv.Itoa(n + 1) }

func (t tasks) UpdateStatus(c context.Context, tr core.Transition) (v core.Task, err error) {
	err = t.withState(c, true, func(s *state) error {
		var ok bool
		v, ok = s.Tasks[tr.TaskID]
		if !ok {
			return fmt.Errorf("task %q not found", tr.TaskID)
		}
		if v.Version != tr.ExpectedVersion || v.Status != tr.From {
			return core.NotApplied(errors.New("version or status conflict"))
		}
		if !(tr.From == "todo" && tr.To == "doing" || tr.From == "doing" && tr.To == "done") {
			return core.NotApplied(errors.New("invalid status transition"))
		}
		v.Status = tr.To
		bump(&v)
		s.Tasks[v.ID] = v
		return nil
	})
	return
}
func (d designs) Get(c context.Context) (v core.Design, err error) {
	err = d.withState(c, false, func(s *state) error {
		if s.Design.Overview == "" {
			return errors.New("design not found")
		}
		v = s.Design
		return nil
	})
	return
}
func (d designs) Put(c context.Context, v core.Design) error {
	return d.withState(c, true, func(s *state) error { s.Design = v; return nil })
}

func (t tasks) IsTaskComplete(ctx context.Context, id string) (bool, error) {
	v, err := t.Get(ctx, id)
	if err != nil {
		return false, err
	}
	return v.Status == "done", nil
}
