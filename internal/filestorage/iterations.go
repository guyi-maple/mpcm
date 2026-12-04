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

func (p Provider) iterations(ctx context.Context, add *core.Iteration) ([]core.Iteration, error) {
	if p.Dir == "" {
		return nil, errors.New("storage directory required")
	}
	if err := os.MkdirAll(p.Dir, 0700); err != nil {
		return nil, err
	}
	path := filepath.Join(p.Dir, "iterations.yaml")
	lock := flock.New(path + ".lock")
	ok, err := lock.TryLockContext(ctx, 10*time.Millisecond)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, errors.New("cannot lock iterations")
	}
	defer lock.Unlock()
	var doc struct {
		Iterations []core.Iteration `yaml:"iterations"`
	}
	b, err := os.ReadFile(path)
	if err == nil {
		if err = yaml.Unmarshal(b, &doc); err != nil {
			return nil, err
		}
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	if add == nil {
		return doc.Iterations, nil
	}
	if add.ID == "" || add.Name == "" || add.State != "active" {
		return nil, errors.New("invalid iteration")
	}
	for _, v := range doc.Iterations {
		if v.ID == add.ID {
			return nil, fmt.Errorf("iteration %q already exists", add.ID)
		}
	}
	doc.Iterations = append(doc.Iterations, *add)
	b, err = yaml.Marshal(doc)
	if err != nil {
		return nil, err
	}
	f, err := os.CreateTemp(p.Dir, ".iterations-*")
	if err != nil {
		return nil, err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(b); err != nil {
		f.Close()
		return nil, err
	}
	if err = f.Close(); err != nil {
		return nil, err
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	if err = os.Rename(f.Name(), path); err != nil {
		return nil, err
	}
	return doc.Iterations, nil
}
func (p Provider) CreateIteration(ctx context.Context, it core.Iteration) error {
	_, err := p.iterations(ctx, &it)
	return err
}
func (p Provider) ListIterations(ctx context.Context) ([]core.Iteration, error) {
	items, err := p.iterations(ctx, nil)
	if err != nil {
		return nil, err
	}
	for i := range items {
		phase, err := p.GetArchivePhase(ctx, items[i].ID)
		if err != nil {
			return nil, err
		}
		if phase == core.ArchiveCompleted {
			items[i].State = "archived"
		}
	}
	return items, nil
}

// IterationDesignStore returns a storage view dedicated to one active iteration.
func (p Provider) IterationDesignStore(ctx context.Context, id string) (core.StorageProvider, error) {
	if id == "" {
		return nil, errors.New("iteration ID required")
	}
	items, err := p.ListIterations(ctx)
	if err != nil {
		return nil, err
	}
	for _, it := range items {
		if it.ID == id {
			if it.State != "active" {
				return nil, errors.New("iteration is not active")
			}
			sum := sha256.Sum256([]byte(id))
			return Provider{Dir: filepath.Join(p.Dir, "iterations", hex.EncodeToString(sum[:]))}, nil
		}
	}
	return nil, fmt.Errorf("iteration %q not found", id)
}
