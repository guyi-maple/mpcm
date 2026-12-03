package application

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"mpcm/internal/domain"
	"mpcm/internal/repository"
	"os"
	"path/filepath"
)

var ErrExists = errors.New("project already exists")
var ErrStale = errors.New("workspace files are invalid or stale")
var ErrConflict = errors.New("project hash has changed")

func hash(b []byte) string        { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }
func ProjectHash(b []byte) string { return "sha256:" + hash(b) }
func Init(ctx context.Context, root string, content []byte) (domain.Project, error) {
	p, err := domain.ParseProject(content)
	if err != nil {
		return p, err
	}
	if err = os.MkdirAll(filepath.Join(root, ".project"), 0755); err != nil {
		return p, err
	}
	s, err := repository.OpenFileSession(ctx, root)
	if err != nil {
		return p, err
	}
	defer s.Close()
	target := filepath.Join(root, ".project", "project.yaml")
	if _, err = os.Lstat(target); err == nil {
		return p, ErrExists
	} else if !errors.Is(err, os.ErrNotExist) {
		return p, err
	}
	return p, repository.WriteFiles(root, map[string][]byte{target: content})
}
func ReadProject(ctx context.Context, root string) (domain.Project, string, error) {
	s, err := repository.OpenFileSession(ctx, root)
	if err != nil {
		return domain.Project{}, "", err
	}
	defer s.Close()
	p, b, err := repository.ReadProject(root)
	return p, ProjectHash(b), err
}
func UpdateProject(ctx context.Context, root string, content []byte, expected string) (domain.Project, error) {
	p, err := domain.ParseProject(content)
	if err != nil {
		return p, err
	}
	s, err := repository.OpenFileSession(ctx, root)
	if err != nil {
		return p, err
	}
	defer s.Close()
	old, err := os.ReadFile(filepath.Join(root, ".project", "project.yaml"))
	if err != nil {
		return p, err
	}
	if ProjectHash(old) != expected {
		return p, ErrConflict
	}
	prior, _, err := repository.ReadProject(root)
	if err != nil {
		return p, err
	}
	have := map[string]bool{}
	for _, m := range p.Modules {
		have[m.ID] = true
	}
	for _, m := range prior.Modules {
		if !have[m.ID] {
			return p, fmt.Errorf("cannot remove iteration %s", m.ID)
		}
	}
	return p, repository.WriteFiles(root, map[string][]byte{filepath.Join(root, ".project", "project.yaml"): content})
}
