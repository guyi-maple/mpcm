package provider

import (
	"context"
	"strings"
	"testing"

	"mpcm/internal/application"
)

func TestCreateIterationGeneratedID(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	project := []byte("schemaVersion: 1\nid: demo\nname: Demo\nobjective: test\ntechnology: {}\nconstraints: []\niterations: []\n")
	if _, err := application.Init(ctx, root, project); err != nil {
		t.Fatal(err)
	}
	created, err := (fileIterations{root: root}).CreateIteration(ctx, CreateIterationOptions{Name: "New"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(created.ID, "iteration-") || created.Name != "New" {
		t.Fatalf("unexpected result: %+v", created)
	}
	current, err := (fileIterations{root: root}).CurrentIteration(ctx)
	if err != nil || current.ID != created.ID {
		t.Fatalf("current iteration: %+v, %v", current, err)
	}
}

func TestCreateRemoteIterationRejectsExplicitIDBeforeWrite(t *testing.T) {
	_, err := (onesIterations{root: t.TempDir()}).CreateIteration(context.Background(), CreateIterationOptions{ID: "requested", Name: "New", Start: "2026-12-03"})
	if err == nil || !strings.Contains(err.Error(), "explicit iteration ID") {
		t.Fatalf("expected unsupported ID error, got %v", err)
	}
}
