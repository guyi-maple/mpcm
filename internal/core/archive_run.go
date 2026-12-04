package core

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"time"
)

type ArchiveStorage interface {
	IterationStore
	IterationStorage
	IterationArchiveStore
	IterationArchiveStateStore
	GetIterationArchive(context.Context, string) (IterationArchive, error)
	CleanIterationSources(context.Context, string) error
	ArchiveTaskIDs(context.Context, string, string) ([]string, error)
}

const IterationLockTTL = time.Minute

// NotApplied marks a failure before a write could take effect.
func NotApplied(err error) error {
	if err == nil {
		return nil
	}
	return errors.Join(err, ErrOperationNotApplied)
}

// ArchiveIteration resumes from the last durable phase under the same lease
// that guards ordinary iteration writes.
func (s Service) ArchiveIteration(ctx context.Context, id string) error {
	storage, ok := s.Storage.(ArchiveStorage)
	completion, canCheck := s.Tasks.(TaskCompletionProvider)
	tasks, canArchive := s.Tasks.(TaskArchiveProvider)
	if !ok || !canCheck || !canArchive || s.TaskNamespace == "" {
		return ErrNotConfigured
	}
	return WithIterationLock(ctx, s.Coordination, id, "iteration archive", IterationLockTTL, func() error {
		phase, err := storage.GetArchivePhase(ctx, id)
		if err != nil {
			return NotApplied(err)
		}
		if phase == ArchiveCompleted {
			return nil
		}
		if phase == "" || phase == ArchiveFrozen {
			// A crash after persisting the snapshot can leave the phase frozen.
			// Continue from that snapshot instead of reading mutable backend data again.
			_, snapshotErr := storage.GetIterationArchive(ctx, id)
			if phase == "" || errors.Is(snapshotErr, fs.ErrNotExist) {
				snapshot, err := s.prepareArchive(ctx, storage, completion, id)
				if err != nil {
					return NotApplied(err)
				}
				if phase == "" {
					if err = storage.AdvanceArchivePhase(ctx, id, "", ArchiveFrozen); err != nil {
						return err
					}
				}
				if err = storage.SaveIterationArchive(ctx, snapshot); err != nil {
					return err
				}
			} else if snapshotErr != nil {
				return NotApplied(snapshotErr)
			}
			if err = storage.AdvanceArchivePhase(ctx, id, ArchiveFrozen, ArchiveSnapshotSaved); err != nil {
				return err
			}
			phase = ArchiveSnapshotSaved
		}
		snapshot, err := storage.GetIterationArchive(ctx, id)
		if err != nil {
			return NotApplied(err)
		}
		if snapshot.TaskNamespace != s.TaskNamespace {
			return NotApplied(errors.New("archive belongs to a different task provider namespace"))
		}
		if phase == ArchiveSnapshotSaved {
			ids := make([]string, 0, len(snapshot.Changes))
			for _, change := range snapshot.Changes {
				ids = append(ids, change.TaskID)
			}
			if err = tasks.ArchiveTasks(ctx, id, ids); err != nil {
				return fmt.Errorf("archive tasks: %w", err)
			}
			if err = storage.AdvanceArchivePhase(ctx, id, phase, ArchiveTasksArchived); err != nil {
				return err
			}
			phase = ArchiveTasksArchived
		}
		if phase == ArchiveTasksArchived {
			if err = storage.CleanIterationSources(ctx, id); err != nil {
				return err
			}
			if err = storage.AdvanceArchivePhase(ctx, id, phase, ArchiveSourcesCleaned); err != nil {
				return err
			}
			phase = ArchiveSourcesCleaned
		}
		return storage.AdvanceArchivePhase(ctx, id, phase, ArchiveCompleted)
	})
}

func (s Service) prepareArchive(ctx context.Context, storage ArchiveStorage, completion TaskCompletionProvider, id string) (IterationArchive, error) {
	items, err := storage.ListIterations(ctx)
	if err != nil {
		return IterationArchive{}, err
	}
	var iteration Iteration
	for _, item := range items {
		if item.ID == id {
			iteration = item
			break
		}
	}
	if iteration.ID == "" {
		return IterationArchive{}, fmt.Errorf("iteration %q not found", id)
	}
	ids, err := storage.ArchiveTaskIDs(ctx, id, s.TaskNamespace)
	if err != nil {
		return IterationArchive{}, err
	}
	for _, taskID := range ids {
		record, err := s.Coordination.Get(ctx, taskID)
		if err != nil {
			return IterationArchive{}, err
		}
		if record.State == "writing" || record.State == "recovery_required" {
			return IterationArchive{}, fmt.Errorf("task %q has an unresolved write", taskID)
		}
	}
	if err = CheckIterationTasksComplete(ctx, completion, ids); err != nil {
		return IterationArchive{}, err
	}
	s.Storage, err = storage.IterationDesignStore(ctx, id)
	if err != nil {
		return IterationArchive{}, err
	}
	design, err := s.Design(ctx)
	if err != nil {
		return IterationArchive{}, err
	}
	all := make([]Task, 0, len(ids))
	for _, taskID := range ids {
		task, err := s.Get(ctx, taskID)
		if err != nil {
			return IterationArchive{}, err
		}
		all = append(all, task)
	}
	snapshot, err := PrepareIterationArchive(iteration, design, all, func(Task) bool { return true })
	snapshot.TaskNamespace = s.TaskNamespace
	return snapshot, err
}
