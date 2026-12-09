package filestorage

import (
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

type membership struct {
	Namespace   string     `yaml:"namespace"`
	TaskID      string     `yaml:"task_id"`
	IterationID string     `yaml:"iteration_id"`
	Task        *core.Task `yaml:"task,omitempty"`
}

func (p Provider) memberships(ctx context.Context, entry *membership) ([]membership, error) {
	if p.Dir == "" {
		return nil, errors.New("storage directory required")
	}
	if err := os.MkdirAll(p.Dir, 0700); err != nil {
		return nil, err
	}
	path := filepath.Join(p.Dir, "iteration-tasks.yaml")
	lock := flock.New(path + ".lock")
	ok, err := lock.TryLockContext(ctx, 10*time.Millisecond)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, errors.New("cannot lock iteration tasks")
	}
	defer lock.Unlock()
	doc := struct {
		Tasks map[string]membership `yaml:"tasks"`
	}{Tasks: map[string]membership{}}
	b, err := os.ReadFile(path)
	if err == nil {
		if err = yaml.Unmarshal(b, &doc); err != nil {
			return nil, err
		}
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	if doc.Tasks == nil {
		doc.Tasks = map[string]membership{}
	}
	if entry != nil {
		if entry.Namespace == "" || entry.TaskID == "" || entry.IterationID == "" {
			return nil, errors.New("namespace, task and iteration required")
		}
		h := sha256.New()
		fmt.Fprintf(h, "%d:%s%d:%s", len(entry.Namespace), entry.Namespace, len(entry.TaskID), entry.TaskID)
		key := hex.EncodeToString(h.Sum(nil))
		if old, ok := doc.Tasks[key]; ok {
			if old.Namespace != entry.Namespace || old.TaskID != entry.TaskID || old.IterationID != entry.IterationID {
				return nil, errors.New("task already belongs to another iteration")
			}
			if entry.Task == nil {
				return nil, nil
			}
		}
		doc.Tasks[key] = *entry
		b, err = yaml.Marshal(doc)
		if err != nil {
			return nil, err
		}
		f, err := os.CreateTemp(p.Dir, ".membership-*")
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
	}
	out := make([]membership, 0, len(doc.Tasks))
	for _, v := range doc.Tasks {
		out = append(out, v)
	}
	return out, nil
}
func (p Provider) AddIterationTask(ctx context.Context, iteration, namespace, id string) error {
	if _, err := p.IterationDesignStore(ctx, iteration); err != nil {
		return core.NotApplied(err)
	}
	_, err := p.memberships(ctx, &membership{Namespace: namespace, TaskID: id, IterationID: iteration})
	return err
}
func (p Provider) ListIterationTasks(ctx context.Context, iteration, namespace string) ([]string, error) {
	if _, err := p.IterationDesignStore(ctx, iteration); err != nil {
		return nil, err
	}
	entries, err := p.memberships(ctx, nil)
	if err != nil {
		return nil, err
	}
	out := []string{}
	for _, v := range entries {
		if v.IterationID == iteration && v.Namespace == namespace {
			out = append(out, v.TaskID)
		}
	}
	sort.Strings(out)
	return out, nil
}
