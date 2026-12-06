package filestorage

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/gofrs/flock"
	"gopkg.in/yaml.v3"
	"mpcm/internal/core"
)

type iterationBinding struct {
	Iteration  string `yaml:"iteration"`
	Namespace  string `yaml:"namespace"`
	ProviderID string `yaml:"provider_id"`
}

func (p Provider) bindings(ctx context.Context, iteration, namespace string, value *core.ProviderIteration) (core.ProviderIteration, bool, error) {
	if iteration == "" || namespace == "" || (value != nil && value.ID == "") {
		return core.ProviderIteration{}, false, errors.New("iteration, task provider namespace and provider iteration ID are required")
	}
	if p.Dir == "" {
		return core.ProviderIteration{}, false, errors.New("storage directory required")
	}
	if err := os.MkdirAll(p.Dir, 0700); err != nil {
		return core.ProviderIteration{}, false, err
	}
	path := filepath.Join(p.Dir, "iteration-bindings.yaml")
	lock := flock.New(path + ".lock")
	ok, err := lock.TryLockContext(ctx, 10*time.Millisecond)
	if err != nil {
		return core.ProviderIteration{}, false, err
	}
	if !ok {
		return core.ProviderIteration{}, false, errors.New("cannot lock iteration bindings")
	}
	defer lock.Unlock()
	var doc struct {
		Bindings []iterationBinding `yaml:"bindings"`
	}
	data, err := os.ReadFile(path)
	if err == nil {
		if err = yaml.Unmarshal(data, &doc); err != nil {
			return core.ProviderIteration{}, false, err
		}
	} else if !os.IsNotExist(err) {
		return core.ProviderIteration{}, false, err
	}
	for _, b := range doc.Bindings {
		if b.Iteration == iteration && b.Namespace == namespace {
			if value != nil && b.ProviderID != value.ID {
				return core.ProviderIteration{}, false, core.NotApplied(fmt.Errorf("iteration already bound to provider iteration %q", b.ProviderID))
			}
			return core.ProviderIteration{ID: b.ProviderID}, true, nil
		}
	}
	if value == nil {
		return core.ProviderIteration{}, false, nil
	}
	// 同一远端迭代不得被同一后端的多个本地迭代使用，以免同步时归属歧义。
	for _, b := range doc.Bindings {
		if b.Namespace == namespace && b.ProviderID == value.ID {
			return core.ProviderIteration{}, false, core.NotApplied(fmt.Errorf("provider iteration already bound to iteration %q", b.Iteration))
		}
	}
	doc.Bindings = append(doc.Bindings, iterationBinding{iteration, namespace, value.ID})
	data, err = yaml.Marshal(doc)
	if err != nil {
		return core.ProviderIteration{}, false, err
	}
	f, err := os.CreateTemp(p.Dir, ".bindings-*")
	if err != nil {
		return core.ProviderIteration{}, false, err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(data); err != nil {
		f.Close()
		return core.ProviderIteration{}, false, err
	}
	if err = f.Close(); err != nil {
		return core.ProviderIteration{}, false, err
	}
	if err = ctx.Err(); err != nil {
		return core.ProviderIteration{}, false, err
	}
	if err = os.Rename(f.Name(), path); err != nil {
		return core.ProviderIteration{}, false, err
	}
	return *value, true, nil
}
func (p Provider) BindProviderIteration(ctx context.Context, iteration, namespace string, value core.ProviderIteration) error {
	if _, err := p.IterationDesignStore(ctx, iteration); err != nil {
		return core.NotApplied(err)
	}
	_, _, err := p.bindings(ctx, iteration, namespace, &value)
	return err
}
func (p Provider) GetProviderIteration(ctx context.Context, iteration, namespace string) (core.ProviderIteration, bool, error) {
	if _, err := p.IterationDesignStore(ctx, iteration); err != nil {
		return core.ProviderIteration{}, false, err
	}
	return p.bindings(ctx, iteration, namespace, nil)
}
