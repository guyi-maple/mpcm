// Package designrefs stores CLI-managed task-to-design-section associations.
package designrefs

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/gofrs/flock"
	"gopkg.in/yaml.v3"
)

type Store struct{ Path string }
type entry struct {
	Namespace string   `yaml:"namespace"`
	TaskID    string   `yaml:"task_id"`
	Refs      []string `yaml:"refs"`
}
type document struct {
	Entries map[string]entry `yaml:"entries"`
}

func key(namespace, id string) string {
	h := sha256.Sum256([]byte(namespace + "\x00" + id))
	return hex.EncodeToString(h[:])
}
func (s Store) access(ctx context.Context, namespace, id string, write bool, refs []string) ([]string, bool, error) {
	if s.Path == "" || namespace == "" || id == "" || strings.ContainsRune(namespace, 0) || strings.ContainsRune(id, 0) {
		return nil, false, errors.New("path, task namespace and ID are required")
	}
	if err := os.MkdirAll(filepath.Dir(s.Path), 0700); err != nil {
		return nil, false, err
	}
	lock := flock.New(s.Path + ".lock")
	ok, err := lock.TryLockContext(ctx, 10*time.Millisecond)
	if err != nil {
		return nil, false, err
	}
	if !ok {
		return nil, false, errors.New("cannot lock design references")
	}
	defer lock.Unlock()
	d := document{Entries: map[string]entry{}}
	b, err := os.ReadFile(s.Path)
	if err == nil {
		if err = yaml.Unmarshal(b, &d); err != nil {
			return nil, false, err
		}
	} else if !os.IsNotExist(err) {
		return nil, false, err
	}
	if d.Entries == nil {
		d.Entries = map[string]entry{}
	}
	k := key(namespace, id)
	v, exists := d.Entries[k]
	if exists && (v.Namespace != namespace || v.TaskID != id) {
		return nil, false, errors.New("design reference key mismatch")
	}
	if !write {
		return append([]string(nil), v.Refs...), exists, nil
	}
	d.Entries[k] = entry{Namespace: namespace, TaskID: id, Refs: append([]string(nil), refs...)}
	b, err = yaml.Marshal(d)
	if err != nil {
		return nil, false, err
	}
	f, err := os.CreateTemp(filepath.Dir(s.Path), ".designrefs-*")
	if err != nil {
		return nil, false, err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(b); err != nil {
		f.Close()
		return nil, false, err
	}
	if err = f.Close(); err != nil {
		return nil, false, err
	}
	if err = ctx.Err(); err != nil {
		return nil, false, err
	}
	if err = os.Rename(f.Name(), s.Path); err != nil {
		return nil, false, err
	}
	return refs, true, nil
}
func (s Store) Get(ctx context.Context, namespace, id string) ([]string, bool, error) {
	return s.access(ctx, namespace, id, false, nil)
}
func (s Store) Put(ctx context.Context, namespace, id string, refs []string) error {
	_, _, err := s.access(ctx, namespace, id, true, refs)
	return err
}
