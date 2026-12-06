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

type carrierBinding struct {
	Iteration  string `yaml:"iteration"`
	Namespace  string `yaml:"namespace"`
	ProviderID string `yaml:"provider_id"`
}

func (p Provider) carrierBindings(ctx context.Context, iteration, namespace string, value *core.ProviderIteration) (core.ProviderIteration, bool, error) {
	if iteration == "" || namespace == "" || (value != nil && value.ID == "") {
		return core.ProviderIteration{}, false, errors.New("iteration, task provider namespace and carrier requirement ID are required")
	}
	if p.Dir == "" {
		return core.ProviderIteration{}, false, errors.New("storage directory required")
	}
	if err := os.MkdirAll(p.Dir, 0700); err != nil {
		return core.ProviderIteration{}, false, err
	}
	path := filepath.Join(p.Dir, "iteration-carriers.yaml")
	lock := flock.New(path + ".lock")
	ok, err := lock.TryLockContext(ctx, 10*time.Millisecond)
	if err != nil {
		return core.ProviderIteration{}, false, err
	}
	if !ok {
		return core.ProviderIteration{}, false, errors.New("cannot lock iteration carriers")
	}
	defer lock.Unlock()
	var doc struct {
		Bindings []carrierBinding `yaml:"bindings"`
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
				return core.ProviderIteration{}, false, core.NotApplied(fmt.Errorf("iteration already bound to carrier requirement %q", b.ProviderID))
			}
			return core.ProviderIteration{ID: b.ProviderID}, true, nil
		}
	}
	if value == nil {
		return core.ProviderIteration{}, false, nil
	}
	// 一个承载需求只属于同一后端的一个本地迭代。
	for _, b := range doc.Bindings {
		if b.Namespace == namespace && b.ProviderID == value.ID {
			return core.ProviderIteration{}, false, core.NotApplied(fmt.Errorf("carrier requirement already bound to iteration %q", b.Iteration))
		}
	}
	doc.Bindings = append(doc.Bindings, carrierBinding{iteration, namespace, value.ID})
	data, err = yaml.Marshal(doc)
	if err != nil {
		return core.ProviderIteration{}, false, err
	}
	f, err := os.CreateTemp(p.Dir, ".carriers-*")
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
func (p Provider) bindCarrierInternal(ctx context.Context, iteration, namespace string, value core.ProviderIteration) error {
	if _, err := p.IterationDesignStore(ctx, iteration); err != nil {
		return core.NotApplied(err)
	}
	_, _, err := p.carrierBindings(ctx, iteration, namespace, &value)
	return err
}
func (p Provider) getCarrierInternal(ctx context.Context, iteration, namespace string) (core.ProviderIteration, bool, error) {
	if _, err := p.IterationDesignStore(ctx, iteration); err != nil {
		return core.ProviderIteration{}, false, err
	}
	return p.carrierBindings(ctx, iteration, namespace, nil)
}

func (p Provider) GetIterationCarrier(ctx context.Context, iteration, namespace string) (string, bool, error) {
	v, found, err := p.getCarrierInternal(ctx, iteration, namespace)
	return v.ID, found, err
}
func (p Provider) PutIterationCarrier(ctx context.Context, iteration, namespace, id string) error {
	return p.bindCarrierInternal(ctx, iteration, namespace, core.ProviderIteration{ID: id})
}
