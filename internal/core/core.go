// Package core 定义与具体后端无关的契约和编排。
package core

import (
	"context"
	"errors"
	"fmt"
)

var ErrNotConfigured = errors.New("provider not configured")

type Task struct {
	ID          string   `json:"id"`
	Title       string   `json:"title"`
	Description string   `json:"description"`
	Status      string   `json:"status"`
	Version     string   `json:"version"`
	DesignRefs  []string `json:"designRefs"`
}
type Design struct {
	Overview string            `json:"overview"`
	Sections map[string]string `json:"sections"`
}
type TaskContext struct {
	Task     Task              `json:"task"`
	Overview string            `json:"overview"`
	Details  map[string]string `json:"details"`
}
type Transition struct {
	TaskID          string `json:"taskId"`
	ExpectedVersion string `json:"expectedVersion"`
	Actor           string `json:"actor"`
	From            string `json:"from"`
	To              string `json:"to"`
}

// TaskProvider 管理任务及设计引用，版本由后端维护。
type TaskProvider interface {
	List(context.Context) ([]Task, error)
	Get(context.Context, string) (Task, error)
	Create(context.Context, Task) (Task, error)
	SetDesignRefs(context.Context, string, string, []string) (Task, error)
	UpdateStatus(context.Context, Transaction, Transition) (Task, error)
}

// AtomicProvider 开启事务；事务必须覆盖 TaskProvider 的读取和写入。
// 两个 provider 必须约定同一事务上下文，禁止用无关的锁冒充事务。
type AtomicProvider interface {
	Begin(context.Context, string) (Transaction, error)
}
type Transaction interface {
	Commit(context.Context) error
	Rollback(context.Context) error
}

// DesignStore 存取整体设计及稳定章节 ID。
type DesignStore interface {
	Get(context.Context) (Design, error)
	Put(context.Context, Design) error
}
type Service struct {
	Tasks   TaskProvider
	Atomic  AtomicProvider
	Designs DesignStore
}

func (s Service) List(c context.Context) ([]Task, error) {
	if s.Tasks == nil {
		return nil, ErrNotConfigured
	}
	return s.Tasks.List(c)
}
func (s Service) Get(c context.Context, id string) (Task, error) {
	if s.Tasks == nil {
		return Task{}, ErrNotConfigured
	}
	return s.Tasks.Get(c, id)
}
func (s Service) Create(c context.Context, t Task) (Task, error) {
	if s.Tasks == nil {
		return Task{}, ErrNotConfigured
	}
	if t.Title == "" {
		return Task{}, errors.New("title is required")
	}
	return s.Tasks.Create(c, t)
}
func (s Service) Design(c context.Context) (Design, error) {
	if s.Designs == nil {
		return Design{}, ErrNotConfigured
	}
	return s.Designs.Get(c)
}
func (s Service) SaveDesign(c context.Context, d Design) error {
	if s.Designs == nil {
		return ErrNotConfigured
	}
	if d.Overview == "" {
		return errors.New("overview is required")
	}
	return s.Designs.Put(c, d)
}
func (s Service) SetRefs(c context.Context, id, version string, refs []string) (Task, error) {
	if s.Tasks == nil || s.Designs == nil {
		return Task{}, ErrNotConfigured
	}
	if version == "" {
		return Task{}, errors.New("expected version is required")
	}
	d, e := s.Designs.Get(c)
	if e != nil {
		return Task{}, e
	}
	for _, r := range refs {
		if _, ok := d.Sections[r]; !ok {
			return Task{}, fmt.Errorf("design section %q not found", r)
		}
	}
	return s.Tasks.SetDesignRefs(c, id, version, refs)
}
func (s Service) Context(c context.Context, id string) (TaskContext, error) {
	if s.Tasks == nil || s.Designs == nil {
		return TaskContext{}, ErrNotConfigured
	}
	t, e := s.Tasks.Get(c, id)
	if e != nil {
		return TaskContext{}, e
	}
	d, e := s.Designs.Get(c)
	if e != nil {
		return TaskContext{}, e
	}
	v := TaskContext{Task: t, Overview: d.Overview, Details: map[string]string{}}
	for _, r := range t.DesignRefs {
		x, ok := d.Sections[r]
		if !ok {
			return TaskContext{}, fmt.Errorf("design section %q not found", r)
		}
		v.Details[r] = x
	}
	return v, nil
}

// Transition 编排事务，任何更新失败均回滚；提交失败时也尝试释放事务。
func (s Service) Transition(c context.Context, t Transition) (result Task, err error) {
	if s.Atomic == nil || s.Tasks == nil {
		return Task{}, ErrNotConfigured
	}
	if t.TaskID == "" || t.ExpectedVersion == "" || t.Actor == "" || t.From == "" || t.To == "" {
		return Task{}, errors.New("task ID, expected version, actor, from and to are required")
	}
	if t.From == t.To {
		return Task{}, errors.New("source and target status must differ")
	}
	tx, err := s.Atomic.Begin(c, t.TaskID)
	if err != nil {
		return Task{}, err
	}
	defer func() {
		if err != nil {
			if rollbackErr := tx.Rollback(context.WithoutCancel(c)); rollbackErr != nil {
				err = errors.Join(err, fmt.Errorf("rollback: %w", rollbackErr))
			}
		}
	}()
	result, err = s.Tasks.UpdateStatus(c, tx, t)
	if err != nil {
		return Task{}, err
	}
	if err = tx.Commit(c); err != nil {
		return Task{}, err
	}
	return result, nil
}
