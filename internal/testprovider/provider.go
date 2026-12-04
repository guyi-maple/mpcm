// Package testprovider 提供仅用于验证工作流的本地测试替身。
package testprovider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/gofrs/flock"
	"mpcm/internal/core"
)

type state struct {
	Next   int                  `json:"next"`
	Tasks  map[string]core.Task `json:"tasks"`
	Design core.Design          `json:"design"`
}
type store struct{ path string }
type tasks struct{ *store }
type atomic struct{ *store }
type designs struct{ *store }

// New 的三个接口共享同一状态文件和跨进程锁，只适合本地测试。
func New(path string) core.Service {
	s := &store{path: path}
	return core.Service{Tasks: tasks{s}, Atomic: atomic{s}, Designs: designs{s}}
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
		s.Next++
		v.ID = strconv.Itoa(s.Next)
		v.Version = "1"
		v.Status = "todo"
		s.Tasks[v.ID] = v
		return nil
	})
	return v, err
}
func (t tasks) SetDesignRefs(c context.Context, id, version string, refs []string) (v core.Task, err error) {
	err = t.withState(c, true, func(s *state) error {
		var ok bool
		v, ok = s.Tasks[id]
		if !ok {
			return fmt.Errorf("task %q not found", id)
		}
		if v.Version != version {
			return errors.New("version conflict")
		}
		v.DesignRefs = refs
		bump(&v)
		s.Tasks[id] = v
		return nil
	})
	return
}
func bump(t *core.Task) { n, _ := strconv.Atoi(t.Version); t.Version = strconv.Itoa(n + 1) }

// testTx 在锁内保留隔离的快照，提交时才写入；回滚不改变状态。
type testTx struct {
	store  *store
	lock   *flock.Flock
	state  state
	closed bool
}

func (a atomic) Begin(c context.Context, id string) (core.Transaction, error) {
	if err := os.MkdirAll(filepath.Dir(a.path), 0700); err != nil {
		return nil, err
	}
	lock := flock.New(a.path + ".lock")
	ok, err := lock.TryLockContext(c, 10*time.Millisecond)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, errors.New("cannot lock test state")
	}
	tx := &testTx{store: a.store, lock: lock, state: state{Tasks: map[string]core.Task{}}}
	data, err := os.ReadFile(a.path)
	if err == nil {
		err = json.Unmarshal(data, &tx.state)
	} else if os.IsNotExist(err) {
		err = nil
	}
	if err != nil {
		lock.Unlock()
		return nil, err
	}
	return tx, nil
}
func (tx *testTx) Commit(c context.Context) error {
	if tx.closed {
		return errors.New("transaction closed")
	}
	if err := c.Err(); err != nil {
		return err
	}
	data, err := json.MarshalIndent(tx.state, "", "  ")
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(tx.store.path), ".mpcm-test-*")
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
	if err = os.Rename(name, tx.store.path); err != nil {
		return err
	}
	tx.closed = true
	return tx.lock.Unlock()
}
func (tx *testTx) Rollback(context.Context) error {
	if tx.closed {
		return nil
	}
	tx.closed = true
	return tx.lock.Unlock()
}
func (t tasks) UpdateStatus(c context.Context, transaction core.Transaction, tr core.Transition) (v core.Task, err error) {
	tx, ok := transaction.(*testTx)
	if !ok || tx.store.path != t.path || tx.closed {
		return v, errors.New("incompatible transaction")
	}
	if err = c.Err(); err != nil {
		return v, err
	}
	v, ok = tx.state.Tasks[tr.TaskID]
	if !ok {
		return v, fmt.Errorf("task %q not found", tr.TaskID)
	}
	if v.Version != tr.ExpectedVersion || v.Status != tr.From {
		return v, errors.New("version or status conflict")
	}
	if !(tr.From == "todo" && tr.To == "doing" || tr.From == "doing" && tr.To == "done") {
		return v, errors.New("invalid status transition")
	}
	v.Status = tr.To
	bump(&v)
	tx.state.Tasks[v.ID] = v
	return v, nil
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
