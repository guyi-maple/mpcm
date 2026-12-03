package application

import (
	"context"
	"mpcm/internal/domain"
	"testing"
)

func TestCreateTaskPreservesIndexAndValidatesParent(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	project := []byte("schemaVersion: 1\nid: demo\nname: Demo\nobjective: test\ntechnology: {}\nconstraints: []\niterations: []\n")
	if _, err := Init(ctx, root, project); err != nil {
		t.Fatal(err)
	}
	if err := CreateIteration(ctx, root, "it", "Iteration"); err != nil {
		t.Fatal(err)
	}
	task := domain.Task{ID: "A", Title: "Title", Description: "Body", DesignRefs: []domain.DesignRef{}, AcceptanceCriteria: []string{}}
	if err := CreateTask(ctx, root, "it", task); err != nil {
		t.Fatal(err)
	}
	if err := CreateTask(ctx, root, "it", task); err == nil {
		t.Fatal("duplicate accepted")
	}
	task.ID = "B"
	task.ParentID = "missing"
	if err := CreateTask(ctx, root, "it", task); err == nil {
		t.Fatal("missing parent accepted")
	}
	task.ParentID = "A"
	if err := CreateTask(ctx, root, "it", task); err != nil {
		t.Fatal(err)
	}
	if err := Validate(ctx, root); err != nil {
		t.Fatal(err)
	}
}
