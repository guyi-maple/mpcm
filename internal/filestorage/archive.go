package filestorage

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"time"

	"github.com/gofrs/flock"
	"gopkg.in/yaml.v3"
	"mpcm/internal/core"
)

// SaveIterationArchive durably records a snapshot without replacing an existing one.
// Repeating the same snapshot is safe; differing snapshots must be reconciled.
func (p Provider) SaveIterationArchive(ctx context.Context, a core.IterationArchive) error {
	if a.Iteration.ID == "" {
		return errors.New("iteration ID required")
	}
	sum := sha256.Sum256([]byte(a.Iteration.ID))
	dir := filepath.Join(p.Dir, "archives")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	path := filepath.Join(dir, hex.EncodeToString(sum[:])+".yaml")
	lock := flock.New(path + ".lock")
	ok, err := lock.TryLockContext(ctx, 10*time.Millisecond)
	if err != nil {
		return err
	}
	if !ok {
		return errors.New("cannot lock archive")
	}
	defer lock.Unlock()
	data, err := yaml.Marshal(a)
	if err != nil {
		return err
	}
	old, err := os.ReadFile(path)
	if err == nil {
		if bytes.Equal(old, data) {
			return nil
		}
		return fmt.Errorf("archive for iteration %q already exists with different content", a.Iteration.ID)
	}
	if !os.IsNotExist(err) {
		return err
	}
	f, err := os.CreateTemp(dir, ".archive-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(data); err != nil {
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

// GetIterationArchive loads the saved snapshot for recovery after interruption.
func (p Provider) GetIterationArchive(ctx context.Context, id string) (core.IterationArchive, error) {
	var a core.IterationArchive
	if id == "" {
		return a, errors.New("iteration ID required")
	}
	if err := ctx.Err(); err != nil {
		return a, err
	}
	sum := sha256.Sum256([]byte(id))
	path := filepath.Join(p.Dir, "archives", hex.EncodeToString(sum[:])+".yaml")
	data, err := os.ReadFile(path)
	if err != nil {
		return a, err
	}
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	decoder.KnownFields(true)
	if err = decoder.Decode(&a); err != nil {
		return a, fmt.Errorf("invalid archive: %w", err)
	}
	if a.Iteration.ID != id {
		return a, errors.New("archive iteration ID mismatch")
	}
	return a, nil
}

// CleanIterationSources removes only the live design and reference documents.
func (p Provider) CleanIterationSources(ctx context.Context, id string) error {
	phase, err := p.GetArchivePhase(ctx, id)
	if err != nil {
		return err
	}
	if phase != core.ArchiveTasksArchived {
		return errors.New("task archival must finish before source cleanup")
	}
	if _, err = p.GetIterationArchive(ctx, id); err != nil {
		return err
	}
	sum := sha256.Sum256([]byte(id))
	dir := filepath.Join(p.Dir, "iterations", hex.EncodeToString(sum[:]))
	for _, name := range []string{"design.yaml", "designrefs.yaml"} {
		if err = ctx.Err(); err != nil {
			return err
		}
		if err = os.Remove(filepath.Join(dir, name)); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	d, err := os.Open(dir)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}

// ArchiveTaskIDs rejects a provider switch that would omit iteration members.
func (p Provider) ArchiveTaskIDs(ctx context.Context, id, namespace string) ([]string, error) {
	entries, err := p.memberships(ctx, nil)
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, entry := range entries {
		if entry.IterationID != id {
			continue
		}
		if entry.Namespace != namespace {
			return nil, errors.New("iteration has tasks in a different task provider namespace")
		}
		ids = append(ids, entry.TaskID)
	}
	sort.Strings(ids)
	return ids, nil
}
