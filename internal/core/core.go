// Package core 定义与具体后端无关的契约和编排。
package core

import (
	"context"
	"errors"
	"fmt"
	"time"
)

var ErrLeaseConflict = errors.New("lease conflict")

var ErrNotConfigured = errors.New("provider not configured")

// TaskStatus 是 CLI 与所有任务 Provider 共用的状态协议。
type TaskStatus string

const (
	StatusTodo  TaskStatus = "todo"
	StatusDoing TaskStatus = "doing"
	StatusDone  TaskStatus = "done"
)

func ValidTaskStatus(s TaskStatus) bool {
	return s == StatusTodo || s == StatusDoing || s == StatusDone
}

type TaskType string

const (
	TaskRequirement TaskType = "requirement"
	TaskSubtask     TaskType = "subtask"
)

// ValidateTaskShape 限制模型为需求及其直接子任务。
func ValidateTaskShape(t Task) error {
	if t.ID == "" || t.Title == "" || t.Version == "" || !ValidTaskStatus(t.Status) {
		return errors.New("incomplete task data")
	}
	switch t.Type {
	case TaskRequirement:
		if t.ParentID != "" {
			return errors.New("requirement cannot have a parent")
		}
	case TaskSubtask:
		if t.ParentID == "" || t.ParentID == t.ID {
			return errors.New("subtask requires a requirement parent")
		}
	default:
		return errors.New("invalid task type")
	}
	return nil
}

type Task struct {
	Type        TaskType   `json:"type" yaml:"type"`
	ID          string     `json:"id"`
	ParentID    string     `json:"parentId,omitempty"`
	Title       string     `json:"title"`
	Description string     `json:"description"`
	Status      TaskStatus `json:"status"`
	Version     string     `json:"version"`
	DesignRefs  []string   `json:"designRefs"`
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
	TaskID          string     `json:"taskId"`
	ExpectedVersion string     `json:"expectedVersion"`
	Actor           string     `json:"actor"`
	From            TaskStatus `json:"from"`
	To              TaskStatus `json:"to"`
}

// TaskHierarchy 描述任务层级；顶层为第 1 层，已知且 MaxDepth 为 0 表示无限制。
type TaskHierarchy struct {
	Known    bool `json:"known"`
	MaxDepth int  `json:"maxDepth"`
}

// TaskProvider 管理任务；ParentID 表示单个直接上级。
// 状态必须映射到 todo、doing、done，版本由后端维护。设计引用由 CLI 独立存储。
type TaskProvider interface {
	Hierarchy() TaskHierarchy
	SelfCheck(context.Context) (TaskProviderCheck, error)
	List(context.Context) ([]Task, error)
	Get(context.Context, string) (Task, error)
	Create(context.Context, Task) (Task, error)
	UpdateStatus(context.Context, Transition) (Task, error)
}

// TaskProviderCheck 区分已发现的问题与无法只读验证的事项。
type TaskProviderCheck struct {
	Provider   string   `json:"provider"`
	Checked    []string `json:"checked,omitempty"`
	Issues     []string `json:"issues"`
	Unverified []string `json:"unverified"`
}

// TaskCompletionProvider reports whether a task maps to StatusDone.
type TaskCompletionProvider interface {
	IsTaskComplete(context.Context, string) (bool, error)
}

func (s Service) EnsureTaskMutable(ctx context.Context, id string) error {
	task, err := s.Get(ctx, id)
	done := task.Status == StatusDone
	if err != nil {
		return err
	}
	if done {
		return errors.New("task is complete and cannot be modified")
	}
	return nil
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

// StorageProvider stores project design and task-to-section associations.
type StorageProvider interface {
	GetDesign(context.Context) (Design, error)
	PutDesign(context.Context, Design) error
	GetReferences(context.Context, string, string) ([]string, bool, error)
	PutReferences(context.Context, string, string, []string) error
}
type Service struct {
	Tasks         TaskProvider
	Coordination  CoordinationProvider
	Storage       StorageProvider
	TaskNamespace string
	TaskData      IterationTaskDataStore
	IterationID   string
}

func (s Service) List(c context.Context) ([]Task, error) {
	if s.TaskData == nil || s.IterationID == "" {
		return nil, ErrNotConfigured
	}
	tasks, err := s.TaskData.ListTaskData(c, s.IterationID, s.TaskNamespace)
	if err != nil {
		return nil, err
	}
	for i := range tasks {
		if s.Storage != nil {
			refs, _, e := s.Storage.GetReferences(c, s.TaskNamespace, tasks[i].ID)
			if e != nil {
				return nil, e
			}
			tasks[i].DesignRefs = refs
		}
	}
	return tasks, nil
}
func (s Service) Get(c context.Context, id string) (Task, error) {
	if s.TaskData == nil || s.IterationID == "" {
		return Task{}, ErrNotConfigured
	}
	t, err := s.TaskData.GetTaskData(c, s.IterationID, s.TaskNamespace, id)
	if err != nil {
		return Task{}, err
	}
	if s.Storage != nil {
		refs, _, e := s.Storage.GetReferences(c, s.TaskNamespace, id)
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
	if s.Storage == nil {
		return Design{}, ErrNotConfigured
	}
	return s.Storage.GetDesign(c)
}
func (s Service) SaveDesign(c context.Context, d Design) error {
	if s.Storage == nil {
		return ErrNotConfigured
	}
	if d.Overview == "" {
		return errors.New("overview is required")
	}
	return s.Storage.PutDesign(c, d)
}
func (s Service) SetRefs(c context.Context, id, version string, refs []string, credential string, token uint64) (Task, error) {
	if s.Tasks == nil || s.Storage == nil {
		return Task{}, NotApplied(ErrNotConfigured)
	}
	if version == "" {
		return Task{}, NotApplied(errors.New("expected version is required"))
	}
	d, e := s.Storage.GetDesign(c)
	if e != nil {
		return Task{}, NotApplied(e)
	}
	for _, r := range refs {
		if _, ok := d.Sections[r]; !ok {
			return Task{}, NotApplied(fmt.Errorf("design section %q not found", r))
		}
	}
	if s.Storage == nil || s.TaskNamespace == "" {
		return Task{}, NotApplied(ErrNotConfigured)
	}
	return s.write(c, id, credential, token, func() (Task, error) {
		t, err := s.Get(c, id)
		if err != nil {
			return Task{}, NotApplied(err)
		}
		if t.Version != version {
			return Task{}, NotApplied(errors.New("version conflict"))
		}
		if err = s.Storage.PutReferences(c, s.TaskNamespace, id, refs); err != nil {
			return Task{}, err
		}
		t.DesignRefs = refs
		return t, nil
	})
}
func (s Service) Context(c context.Context, id string) (TaskContext, error) {
	if s.Tasks == nil || s.Storage == nil {
		return TaskContext{}, ErrNotConfigured
	}
	t, e := s.Get(c, id)
	if e != nil {
		return TaskContext{}, e
	}
	d, e := s.Storage.GetDesign(c)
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
		return Task{}, NotApplied(ErrNotConfigured)
	}
	if err := s.EnsureTaskMutable(c, id); err != nil {
		return Task{}, NotApplied(err)
	}
	r, err := s.Coordination.BeginWrite(c, id, credential, token)
	if err != nil {
		if errors.Is(err, ErrLeaseConflict) {
			return Task{}, NotApplied(err)
		}
		return Task{}, err
	}
	if err = s.EnsureTaskMutable(c, id); err != nil {
		_, finishErr := s.Coordination.EndWrite(context.WithoutCancel(c), id, r.OperationID, true)
		if finishErr != nil {
			return Task{}, fmt.Errorf("finish write reservation: %w", finishErr)
		}
		return Task{}, NotApplied(err)
	}
	result, err := fn()
	_, finishErr := s.Coordination.EndWrite(context.WithoutCancel(c), id, r.OperationID, err == nil || errors.Is(err, ErrOperationNotApplied))
	if finishErr != nil {
		return Task{}, fmt.Errorf("finish write after result %v: %w", err, finishErr)
	}
	return result, err
}
func (s Service) Transition(c context.Context, t Transition, credential string, token uint64) (Task, error) {
	if t.TaskID == "" || t.ExpectedVersion == "" || t.Actor == "" || !ValidTaskStatus(t.From) || !ValidTaskStatus(t.To) || t.From == t.To {
		return Task{}, NotApplied(errors.New("invalid transition"))
	}
	return s.write(c, t.TaskID, credential, token, func() (Task, error) {
		current, err := s.Get(c, t.TaskID)
		if err != nil {
			return Task{}, NotApplied(err)
		}
		if current.Version != t.ExpectedVersion || current.Status != t.From {
			return Task{}, NotApplied(errors.New("version or status conflict"))
		}
		updated, err := s.Tasks.UpdateStatus(c, t)
		if err != nil {
			return Task{}, err
		}
		if updated.ID != current.ID || updated.Type != current.Type || updated.ParentID != current.ParentID || updated.Status != t.To {
			return Task{}, fmt.Errorf("task %q updated remotely but returned unexpected data; reconcile", t.TaskID)
		}

		if s.TaskData == nil {
			return Task{}, fmt.Errorf("task %q updated remotely but local storage unavailable; reconcile", t.TaskID)
		}
		if err = s.TaskData.PutTaskData(context.WithoutCancel(c), s.IterationID, s.TaskNamespace, updated); err != nil {
			return Task{}, fmt.Errorf("task %q updated remotely but local update failed; reconcile: %w", t.TaskID, err)
		}
		return updated, nil
	})
}
