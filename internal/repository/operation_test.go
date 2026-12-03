package repository

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestOperationRecoveryAtEachPhase(t *testing.T) {
	for _, phase := range []struct {
		stage string
		index int
	}{{"journal", 0}, {"file", 0}, {"file", 1}, {"before-cleanup", 2}} {
		t.Run(phase.stage+string(rune('0'+phase.index)), func(t *testing.T) {
			root := t.TempDir()
			dir := filepath.Join(root, ".project")
			if err := os.MkdirAll(dir, 0755); err != nil {
				t.Fatal(err)
			}
			a, b := filepath.Join(dir, "a"), filepath.Join(dir, "b")
			if err := os.WriteFile(a, []byte("old"), 0600); err != nil {
				t.Fatal(err)
			}
			injected := errors.New("interrupted")
			err := writeFiles(root, map[string][]byte{a: []byte("new"), b: []byte("created")}, func(stage string, index int) error {
				if stage == phase.stage && index == phase.index {
					return injected
				}
				return nil
			})
			if !errors.Is(err, injected) {
				t.Fatalf("expected interruption: %v", err)
			}
			session, err := OpenFileSession(context.Background(), root)
			if err != nil {
				t.Fatal(err)
			}
			if err = session.Close(); err != nil {
				t.Fatal(err)
			}
			for path, want := range map[string]string{a: "new", b: "created"} {
				data, err := os.ReadFile(path)
				if err != nil || string(data) != want {
					t.Fatalf("%s: %q %v", path, data, err)
				}
			}
			if _, err := os.Stat(operationPath(root)); !os.IsNotExist(err) {
				t.Fatalf("journal remains: %v", err)
			}
		})
	}
}

func TestOperationRecoveryConflictPreservesFiles(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, ".project")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	a, b := filepath.Join(dir, "a"), filepath.Join(dir, "b")
	if err := os.WriteFile(a, []byte("old"), 0600); err != nil {
		t.Fatal(err)
	}
	injected := errors.New("interrupted")
	err := writeFiles(root, map[string][]byte{a: []byte("new"), b: []byte("new")}, func(stage string, index int) error {
		if stage == "journal" {
			return injected
		}
		return nil
	})
	if !errors.Is(err, injected) {
		t.Fatal(err)
	}
	if err = os.WriteFile(a, []byte("external"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = OpenFileSession(context.Background(), root); err == nil || !strings.Contains(err.Error(), "conflict") {
		t.Fatalf("expected conflict: %v", err)
	}
	data, err := os.ReadFile(a)
	if err != nil || string(data) != "external" {
		t.Fatalf("external change lost: %s %v", data, err)
	}
	if _, err = os.Stat(b); !os.IsNotExist(err) {
		t.Fatalf("other file changed: %v", err)
	}
	if _, err = os.Stat(operationPath(root)); err != nil {
		t.Fatalf("journal missing: %v", err)
	}
}
