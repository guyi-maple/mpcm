// Package designstore persists the CLI-managed project design in a local file.
package designstore

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/gofrs/flock"
	"gopkg.in/yaml.v3"
	"mpcm/internal/core"
)

type Store struct{ Path string }

var _ core.DesignStore = Store{}

type document struct {
	Overview string            `yaml:"overview"`
	Sections map[string]string `yaml:"sections"`
}

func (s Store) withLock(ctx context.Context, fn func() error) error {
	if s.Path == "" {
		return errors.New("design path is required")
	}
	if err := os.MkdirAll(filepath.Dir(s.Path), 0700); err != nil {
		return err
	}
	lock := flock.New(s.Path + ".lock")
	ok, err := lock.TryLockContext(ctx, 10*time.Millisecond)
	if err != nil {
		return err
	}
	if !ok {
		return errors.New("cannot lock design file")
	}
	defer lock.Unlock()
	return fn()
}
func (s Store) Get(ctx context.Context) (out core.Design, err error) {
	err = s.withLock(ctx, func() error {
		b, e := os.ReadFile(s.Path)
		if os.IsNotExist(e) {
			return errors.New("design not found")
		}
		if e != nil {
			return e
		}
		var d document
		decoder := yaml.NewDecoder(bytes.NewReader(b))
		decoder.KnownFields(true)
		if e = decoder.Decode(&d); e != nil {
			return fmt.Errorf("invalid design: %w", e)
		}
		var extra any
		if e = decoder.Decode(&extra); e != io.EOF {
			if e == nil {
				return errors.New("multiple design documents")
			}
			return e
		}
		if d.Overview == "" {
			return errors.New("design overview is required")
		}
		out = core.Design{Overview: d.Overview, Sections: d.Sections}
		return nil
	})
	return
}
func (s Store) Put(ctx context.Context, v core.Design) error {
	if v.Overview == "" {
		return errors.New("design overview is required")
	}
	return s.withLock(ctx, func() error {
		b, err := yaml.Marshal(document{Overview: v.Overview, Sections: v.Sections})
		if err != nil {
			return err
		}
		f, err := os.CreateTemp(filepath.Dir(s.Path), ".design-*")
		if err != nil {
			return err
		}
		defer os.Remove(f.Name())
		if _, err = f.Write(b); err != nil {
			f.Close()
			return err
		}
		if err = f.Close(); err != nil {
			return err
		}
		if err = ctx.Err(); err != nil {
			return err
		}
		return os.Rename(f.Name(), s.Path)
	})
}
