// Package core 定义与具体后端无关的契约和编排。
package core

import (
	"context"
	"errors"
	"fmt"
	"time"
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

// TaskProvider 管理任务，版本由后端维护；设计引用由 CLI 独立存储。
type TaskProvider interface {
	List(context.Context) ([]Task, error)
	Get(context.Context, string) (Task, error)
	Create(context.Context, Task) (Task, error)
	UpdateStatus(context.Context, Transition) (Task, error)
}

// LeaseRecord describes one task's coordination state. A lease coordinates
// cooperating callers; it does not make a TaskProvider write transactional.
type LeaseRecord struct {
	TaskID         string    `json:"task_id"`
	State          string    `json:"state"`
	Owner          string    `json:"owner,omitempty"`
	SessionID      string    `json:"session_id,omitempty"`
	Generation     uint64    `json:"generation"`
	ExpiresAt      time.Time `json:"expires_at,omitempty"`
	RecoveryActor  string    `json:"recovery_actor,omitempty"`
	RecoveryReason string    `json:"recovery_reason,omitempty"`
	RecoveryAt     time.Time `json:"recovery_at,omitempty"`
	Revision       string    `json:"-"`
	CredentialHash string    `json:"credential_hash,omitempty"`
	OperationID    string    `json:"operation_id,omitempty"`
}

// CoordinationProvider arbitrates task leases. Expiry does not release a task;
// recovery requires an explicit authorized transition and reconciliation.
// The CLI uses this interface to reserve writes and coordinate recovery.
type CoordinationProvider interface {
	Get(context.Context, string) (LeaseRecord, error)
	Acquire(context.Context, string, string, string, time.Duration) (LeaseRecord, error)
	Renew(context.Context, string, string, string, uint64, time.Duration) (LeaseRecord, error)
	Release(context.Context, string, string, string, uint64) (LeaseRecord, error)
	BeginRecovery(context.Context, string, string, string, string) (LeaseRecord, error)
	CompleteRecovery(context.Context, string, string) (LeaseRecord, error)
	BeginWrite(context.Context, string, string, uint64) (LeaseRecord, error)
	EndWrite(context.Context, string, string, bool) (LeaseRecord, error)
}

// ReferenceStore persists task-to-section associations independently of task backends.
type ReferenceStore interface {
	Get(context.Context, string, string) ([]string, bool, error)
	Put(context.Context, string, string, []string) error
}

// DesignStore 存取整体设计及稳定章节 ID。
type DesignStore interface {
	Get(context.Context) (Design, error)
	Put(context.Context, Design) error
}
type Service struct {
	Tasks         TaskProvider
	Coordination  CoordinationProvider
	Designs       DesignStore
	References    ReferenceStore
	TaskNamespace string
}

func (s Service) List(c context.Context) ([]Task, error) {
	if s.Tasks == nil {
		return nil, ErrNotConfigured
	}
	tasks, err := s.Tasks.List(c)
	if err != nil {
		return nil, err
	}
	if s.References != nil {
		for i := range tasks {
			refs, _, e := s.References.Get(c, s.TaskNamespace, tasks[i].ID)
			if e != nil {
				return nil, e
			}
			tasks[i].DesignRefs = refs
		}
	}
	return tasks, nil
}
func (s Service) Get(c context.Context, id string) (Task, error) {
	if s.Tasks == nil {
		return Task{}, ErrNotConfigured
	}
	t, err := s.Tasks.Get(c, id)
	if err != nil {
		return t, err
	}
	if s.References != nil {
		refs, _, e := s.References.Get(c, s.TaskNamespace, id)
		if e != nil {
			return Task{}, e
		}
		t.DesignRefs = refs
	}
	return t, nil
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
func (s Service) SetRefs(c context.Context, id, version string, refs []string, credential string, token uint64) (Task, error) {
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
	if s.References == nil || s.TaskNamespace == "" {
		return Task{}, ErrNotConfigured
	}
	return s.write(c, id, credential, token, func() (Task, error) {
		t, err := s.Tasks.Get(c, id)
		if err != nil {
			return Task{}, err
		}
		if t.Version != version {
			return Task{}, errors.New("version conflict")
		}
		if err = s.References.Put(c, s.TaskNamespace, id, refs); err != nil {
			return Task{}, err
		}
		t.DesignRefs = refs
		return t, nil
	})
}
func (s Service) Context(c context.Context, id string) (TaskContext, error) {
	if s.Tasks == nil || s.Designs == nil {
		return TaskContext{}, ErrNotConfigured
	}
	t, e := s.Get(c, id)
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

// write reserves the task before invoking its backend. An uncertain failure leaves
// the reservation in recovery_required and prevents another lease being issued.
func (s Service) write(c context.Context, id, credential string, token uint64, fn func() (Task, error)) (Task, error) {
	if s.Coordination == nil || s.Tasks == nil {
		return Task{}, ErrNotConfigured
	}
	r, err := s.Coordination.BeginWrite(c, id, credential, token)
	if err != nil {
		return Task{}, err
	}
	result, err := fn()
	_, finishErr := s.Coordination.EndWrite(context.WithoutCancel(c), id, r.OperationID, err == nil)
	if finishErr != nil {
		return Task{}, errors.Join(err, fmt.Errorf("finish write: %w", finishErr))
	}
	return result, err
}
func (s Service) Transition(c context.Context, t Transition, credential string, token uint64) (Task, error) {
	if t.TaskID == "" || t.ExpectedVersion == "" || t.Actor == "" || t.From == "" || t.To == "" || t.From == t.To {
		return Task{}, errors.New("invalid transition")
	}
	return s.write(c, t.TaskID, credential, token, func() (Task, error) { return s.Tasks.UpdateStatus(c, t) })
}
