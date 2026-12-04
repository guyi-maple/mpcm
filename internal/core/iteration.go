package core

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"time"
)

// Iteration identifies a unit of work and its lifecycle.
type Iteration struct {
	ID    string `json:"id" yaml:"id"`
	Name  string `json:"name" yaml:"name"`
	State string `json:"state" yaml:"state"`
}

// FeatureChange preserves the source task and referenced design sections.
type FeatureChange struct {
	TaskID      string            `json:"task_id" yaml:"task_id"`
	ParentID    string            `json:"parent_id,omitempty" yaml:"parent_id,omitempty"`
	Title       string            `json:"title" yaml:"title"`
	Description string            `json:"description" yaml:"description"`
	Sections    map[string]string `json:"sections" yaml:"sections"`
}

// IterationArchive is a deterministic snapshot prepared before any deletion.
type IterationArchive struct {
	Iteration     Iteration         `json:"iteration" yaml:"iteration"`
	TaskNamespace string            `json:"task_namespace,omitempty" yaml:"task_namespace,omitempty"`
	Overview      string            `json:"overview" yaml:"overview"`
	Sections      map[string]string `json:"sections,omitempty" yaml:"sections,omitempty"`
	Changes       []FeatureChange   `json:"changes" yaml:"changes"`
}

// PrepareIterationArchive assembles the completed iteration's source material.
// The provider supplies completion semantics because status values differ across backends.
func PrepareIterationArchive(iter Iteration, design Design, tasks []Task, isComplete func(Task) bool) (IterationArchive, error) {
	if iter.ID == "" || iter.Name == "" {
		return IterationArchive{}, errors.New("iteration ID and name are required")
	}
	if iter.State != "active" {
		return IterationArchive{}, errors.New("iteration is not active")
	}
	if design.Overview == "" {
		return IterationArchive{}, errors.New("design overview is required")
	}
	if isComplete == nil {
		return IterationArchive{}, errors.New("task completion check is required")
	}
	archive := IterationArchive{Iteration: iter, Overview: design.Overview, Sections: design.Sections, Changes: make([]FeatureChange, 0, len(tasks))}
	seen := map[string]bool{}
	for _, t := range tasks {
		if t.ID == "" || seen[t.ID] {
			return IterationArchive{}, fmt.Errorf("invalid or duplicate task ID %q", t.ID)
		}
		seen[t.ID] = true
		if !isComplete(t) {
			return IterationArchive{}, fmt.Errorf("task %q is not complete", t.ID)
		}
		change := FeatureChange{TaskID: t.ID, ParentID: t.ParentID, Title: t.Title, Description: t.Description, Sections: map[string]string{}}
		for _, id := range t.DesignRefs {
			section, ok := design.Sections[id]
			if !ok {
				return IterationArchive{}, fmt.Errorf("design section %q not found", id)
			}
			change.Sections[id] = section
		}
		archive.Changes = append(archive.Changes, change)
	}
	sort.Slice(archive.Changes, func(i, j int) bool { return archive.Changes[i].TaskID < archive.Changes[j].TaskID })
	return archive, nil
}

// IterationStore persists iteration metadata.
type IterationStore interface {
	CreateIteration(context.Context, Iteration) error
	ListIterations(context.Context) ([]Iteration, error)
}

// IterationStorage opens an iteration-specific design and reference store.
type IterationStorage interface {
	IterationDesignStore(context.Context, string) (StorageProvider, error)
}

// IterationTaskStore records task membership within a provider namespace.
type IterationTaskStore interface {
	AddIterationTask(context.Context, string, string, string) error
	ListIterationTasks(context.Context, string, string) ([]string, error)
}

// IterationArchiveStore persists an immutable iteration archive snapshot.
type IterationArchiveStore interface {
	SaveIterationArchive(context.Context, IterationArchive) error
}

// TaskArchiveProvider archives a fixed set of completed tasks. Implementations
// must treat retries of the same iteration and task set as idempotent.
type TaskArchiveProvider interface {
	ArchiveTasks(context.Context, string, []string) error
}

// ArchivePhase records the last durably completed archive step.
type ArchivePhase string

const (
	ArchiveFrozen         ArchivePhase = "frozen"
	ArchiveSnapshotSaved  ArchivePhase = "snapshot_saved"
	ArchiveTasksArchived  ArchivePhase = "tasks_archived"
	ArchiveSourcesCleaned ArchivePhase = "sources_cleaned"
	ArchiveCompleted      ArchivePhase = "completed"
)

// NextArchivePhase enforces the order needed for safe recovery. Repeating the
// current phase is allowed, but skipping a step is not.
func NextArchivePhase(current, next ArchivePhase) error {
	if current == next {
		switch current {
		case ArchiveFrozen, ArchiveSnapshotSaved, ArchiveTasksArchived, ArchiveSourcesCleaned, ArchiveCompleted:
			return nil
		}
		return fmt.Errorf("unknown archive phase %q", current)
	}
	allowed := map[ArchivePhase]ArchivePhase{ArchiveFrozen: ArchiveSnapshotSaved, ArchiveSnapshotSaved: ArchiveTasksArchived, ArchiveTasksArchived: ArchiveSourcesCleaned, ArchiveSourcesCleaned: ArchiveCompleted}
	if allowed[current] != next || next == "" {
		return fmt.Errorf("invalid archive phase transition %q to %q", current, next)
	}
	return nil
}

// IterationArchiveStateStore persists compare-and-set archive progress.
type IterationArchiveStateStore interface {
	GetArchivePhase(context.Context, string) (ArchivePhase, error)
	AdvanceArchivePhase(context.Context, string, ArchivePhase, ArchivePhase) error
}

// ArchiveLock holds a coordination lease for one iteration archive attempt.
type ArchiveLock struct {
	Key        string
	Owner      string
	Credential string
	Generation uint64
}

// AcquireArchiveLock arbitrates concurrent archive attempts through the same
// CoordinationProvider used by task leases. Callers must retain the credential
// until the attempt has either completed or been explicitly recovered.
func AcquireArchiveLock(ctx context.Context, coordination CoordinationProvider, iterationID, owner string, ttl time.Duration) (ArchiveLock, error) {
	if coordination == nil {
		return ArchiveLock{}, ErrNotConfigured
	}
	if iterationID == "" || owner == "" || ttl <= 0 {
		return ArchiveLock{}, errors.New("iteration ID, owner and positive lease duration required")
	}
	var secret [32]byte
	if _, err := rand.Read(secret[:]); err != nil {
		return ArchiveLock{}, err
	}
	key := IterationLockKey(iterationID)
	credential := hex.EncodeToString(secret[:])
	record, err := coordination.Acquire(ctx, key, owner, credential, ttl)
	if err != nil {
		return ArchiveLock{}, err
	}
	return ArchiveLock{Key: key, Owner: owner, Credential: credential, Generation: record.Generation}, nil
}
func (l ArchiveLock) Release(ctx context.Context, coordination CoordinationProvider) error {
	if coordination == nil {
		return ErrNotConfigured
	}
	_, err := coordination.Release(ctx, l.Key, l.Owner, l.Credential, l.Generation)
	return err
}

// Renew extends an archive lease without changing its owner or fencing token.
func (l ArchiveLock) Renew(ctx context.Context, coordination CoordinationProvider, ttl time.Duration) error {
	if coordination == nil {
		return ErrNotConfigured
	}
	if l.Key == "" || l.Owner == "" || l.Credential == "" || ttl <= 0 {
		return errors.New("valid archive lock and positive lease duration required")
	}
	_, err := coordination.Renew(ctx, l.Key, l.Owner, l.Credential, l.Generation, ttl)
	return err
}

// ErrOperationNotApplied identifies an operation failure that guarantees no write occurred.
var ErrOperationNotApplied = errors.New("operation was not applied")

// WithIterationLock retains the lease when the operation outcome is unknown.
// A failure wrapping ErrOperationNotApplied is known not to have written and
// releases the lease. Providers must not use that marker for uncertain results.
func WithIterationLock(ctx context.Context, coordination CoordinationProvider, iterationID, owner string, ttl time.Duration, operation func() error) error {
	if operation == nil {
		return errors.New("iteration operation is required")
	}
	lock, err := AcquireArchiveLock(ctx, coordination, iterationID, owner, ttl)
	if err != nil {
		return err
	}
	err = operation()
	if err != nil && !errors.Is(err, ErrOperationNotApplied) {
		return fmt.Errorf("iteration operation failed; lease retained for recovery: %w", err)
	}
	releaseCtx := context.WithoutCancel(ctx)
	releaseErr := lock.Release(releaseCtx, coordination)
	if errors.Is(releaseErr, ErrLeaseConflict) {
		// Expiry does not allow a competing owner. Renew only this lease
		// so a long but completed operation can release it normally.
		if renewErr := lock.Renew(releaseCtx, coordination, ttl); renewErr == nil {
			releaseErr = lock.Release(releaseCtx, coordination)
		}
	}
	if releaseErr != nil {
		return errors.Join(err, fmt.Errorf("release iteration lock: %w", releaseErr))
	}
	return err
}

// CheckIterationTasksComplete checks every task using backend-specific terminal
// state semantics. It does not freeze tasks; callers must coordinate in-flight
// writes separately before using the result for archival.
func CheckIterationTasksComplete(ctx context.Context, provider TaskCompletionProvider, ids []string) error {
	if provider == nil {
		return errors.New("task completion provider is required")
	}
	seen := map[string]bool{}
	for _, id := range ids {
		if id == "" || seen[id] {
			return fmt.Errorf("invalid or duplicate task ID %q", id)
		}
		seen[id] = true
		done, err := provider.IsTaskComplete(ctx, id)
		if err != nil {
			return fmt.Errorf("check task %q: %w", id, err)
		}
		if !done {
			return fmt.Errorf("task %q is not complete", id)
		}
	}
	return nil
}

func IterationLockKey(id string) string {
	sum := sha256.Sum256([]byte(id))
	return "mpcm:iteration-archive:" + hex.EncodeToString(sum[:])
}

// ProviderIteration 是任务后端中的迭代标识，与本地迭代生命周期无关。
type ProviderIteration struct {
	ID string `json:"id"`
}

// IterationTaskProvider 在创建时接收后端迭代，便于日后按该迭代同步任务。
type IterationTaskProvider interface {
	CreateInIteration(context.Context, Task, ProviderIteration) (Task, error)
}

// IterationBindingStore 将本地迭代映射到特定任务后端命名空间。
type IterationBindingStore interface {
	BindProviderIteration(context.Context, string, string, ProviderIteration) error
	GetProviderIteration(context.Context, string, string) (ProviderIteration, bool, error)
}

// IterationTaskSyncProvider 提供后端指定迭代中的完整任务集合。
type IterationTaskSyncProvider interface {
	ListInIteration(context.Context, ProviderIteration) ([]Task, error)
}

// IterationCarrierProvider 创建自动承载任务的后端需求。
type IterationCarrierProvider interface {
	CreateCarrierRequirement(context.Context, ProviderIteration, string) (string, error)
}

// RequirementStatusProvider 提供需求状态规则，普通任务后端无需实现。
type RequirementStatusProvider interface {
	ApproveCarrierRequirement(context.Context, string) error
	CheckCarrierRequirement(context.Context, string) error
	CheckClaimRequirement(context.Context, string) (string, error)
	AfterClaimRequirement(context.Context, string) error
}

// IterationCarrierStore 按迭代和后端命名空间持久化承载需求。
type IterationCarrierStore interface {
	GetIterationCarrier(context.Context, string, string) (string, bool, error)
	PutIterationCarrier(context.Context, string, string, string) error
}

// TaskProviderValidator 在任何创建操作之前校验后端任务类型配置。
type TaskProviderValidator interface{ ValidateTaskType(context.Context) error }
