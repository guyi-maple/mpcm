package filestorage

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/gofrs/flock"
	"gopkg.in/yaml.v3"
	"mpcm/internal/core"
)

type archiveState struct {
	IterationID string            `yaml:"iteration_id"`
	Phase       core.ArchivePhase `yaml:"phase"`
}

// AdvanceArchivePhase compares the stored phase and persists the next phase.
// A zero expected phase initializes a frozen record; retries are idempotent.
func (p Provider) AdvanceArchivePhase(ctx context.Context, id string, expected, next core.ArchivePhase) error {
	if id == "" || p.Dir == "" {
		return errors.New("iteration ID and storage directory required")
	}
	h := sha256.Sum256([]byte(id))
	dir := filepath.Join(p.Dir, "archives")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	path := filepath.Join(dir, hex.EncodeToString(h[:])+".state.yaml")
	lock := flock.New(path + ".lock")
	ok, err := lock.TryLockContext(ctx, 10*time.Millisecond)
	if err != nil {
		return err
	}
	if !ok {
		return errors.New("cannot lock archive state")
	}
	defer lock.Unlock()
	var state archiveState
	b, err := os.ReadFile(path)
	if err == nil {
		if err = yaml.Unmarshal(b, &state); err != nil {
			return err
		}
		if state.IterationID != id {
			return errors.New("archive state iteration mismatch")
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	if state.Phase == next && next != "" {
		return nil
	}
	if state.Phase != expected {
		return fmt.Errorf("archive phase conflict: got %q, expected %q", state.Phase, expected)
	}
	if expected == "" {
		if next != core.ArchiveFrozen {
			return errors.New("first archive phase must be frozen")
		}
	} else if err = core.NextArchivePhase(expected, next); err != nil {
		return err
	}
	b, err = yaml.Marshal(archiveState{IterationID: id, Phase: next})
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".archive-state-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(b); err != nil {
		f.Close()
		return err
	}
	if err = f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	if err = os.Rename(f.Name(), path); err != nil {
		return err
	}
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}

// GetArchivePhase returns the last recorded phase for a recovery attempt.
func (p Provider) GetArchivePhase(ctx context.Context, id string) (core.ArchivePhase, error) {
	if id == "" || p.Dir == "" {
		return "", errors.New("iteration ID and storage directory required")
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	h := sha256.Sum256([]byte(id))
	path := filepath.Join(p.Dir, "archives", hex.EncodeToString(h[:])+".state.yaml")
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	var state archiveState
	if err = yaml.Unmarshal(b, &state); err != nil {
		return "", err
	}
	if state.IterationID != id {
		return "", errors.New("archive state iteration mismatch")
	}
	switch state.Phase {
	case core.ArchiveFrozen, core.ArchiveSnapshotSaved, core.ArchiveTasksArchived, core.ArchiveSourcesCleaned, core.ArchiveCompleted:
		return state.Phase, nil
	default:
		return "", fmt.Errorf("invalid archive phase %q", state.Phase)
	}
}
