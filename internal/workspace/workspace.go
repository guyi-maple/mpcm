// Package workspace locates project workspaces.
package workspace

import (
	"fmt"
	"os"
	"path/filepath"
)

// Discover finds the nearest ancestor containing .project/project.yaml.
// An explicit root identifies that directory directly.
func Discover(root, cwd string) (string, error) {
	if root != "" {
		p, err := filepath.Abs(root)
		if err != nil {
			return "", err
		}
		p, err = filepath.EvalSymlinks(p)
		if err != nil {
			return "", err
		}
		if shared, ok, err := sharedIfPresent(p); err != nil {
			return "", err
		} else if ok {
			return shared, nil
		}
		if s, err := os.Stat(filepath.Join(p, ".project", "project.yaml")); err != nil || !s.Mode().IsRegular() {
			return "", fmt.Errorf("workspace not found at %s: %w", p, os.ErrNotExist)
		}
		return p, nil
	}
	p, err := filepath.Abs(cwd)
	if err != nil {
		return "", err
	}
	p, err = filepath.EvalSymlinks(p)
	if err != nil {
		return "", err
	}
	for {
		if shared, ok, err := sharedIfPresent(p); err != nil {
			return "", err
		} else if ok {
			return shared, nil
		}
		if s, err := os.Stat(filepath.Join(p, ".project", "project.yaml")); err == nil && s.Mode().IsRegular() {
			return p, nil
		}
		parent := filepath.Dir(p)
		if parent == p {
			break
		}
		p = parent
	}
	return "", fmt.Errorf("workspace not found: %w", os.ErrNotExist)
}
