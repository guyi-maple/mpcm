package filestorage

import (
	"context"
	"mpcm/internal/core"
	"testing"
)

func TestIterationsPersistAndRejectDuplicates(t *testing.T) {
	p := Provider{Dir: t.TempDir()}
	ctx := context.Background()
	i := core.Iteration{ID: "v1", Name: "迭代一", State: "active"}
	if err := p.CreateIteration(ctx, i); err != nil {
		t.Fatal(err)
	}
	if err := p.CreateIteration(ctx, i); err == nil {
		t.Fatal("duplicate iteration accepted")
	}
	items, err := (Provider{Dir: p.Dir}).ListIterations(ctx)
	if err != nil || len(items) != 1 || items[0] != i {
		t.Fatalf("%+v %v", items, err)
	}
}

func TestIterationDesignIsolation(t *testing.T) {
	ctx := context.Background()
	p := Provider{Dir: t.TempDir()}
	for _, id := range []string{"a", "b"} {
		if err := p.CreateIteration(ctx, core.Iteration{ID: id, Name: id, State: "active"}); err != nil {
			t.Fatal(err)
		}
	}
	a, err := p.IterationDesignStore(ctx, "a")
	if err != nil {
		t.Fatal(err)
	}
	b, err := p.IterationDesignStore(ctx, "b")
	if err != nil {
		t.Fatal(err)
	}
	if err = a.PutDesign(ctx, core.Design{Overview: "design a"}); err != nil {
		t.Fatal(err)
	}
	if _, err = b.GetDesign(ctx); err == nil {
		t.Fatal("other iteration sees design")
	}
	if _, err = p.IterationDesignStore(ctx, "missing"); err == nil {
		t.Fatal("missing iteration accepted")
	}
}

func TestIterationTaskMembership(t *testing.T) {
	ctx := context.Background()
	p := Provider{Dir: t.TempDir()}
	for _, id := range []string{"a", "b"} {
		if err := p.CreateIteration(ctx, core.Iteration{ID: id, Name: id, State: "active"}); err != nil {
			t.Fatal(err)
		}
	}
	if err := p.AddIterationTask(ctx, "a", "project", "1"); err != nil {
		t.Fatal(err)
	}
	if err := p.AddIterationTask(ctx, "a", "project", "1"); err != nil {
		t.Fatal(err)
	}
	if err := p.AddIterationTask(ctx, "b", "project", "1"); err == nil {
		t.Fatal("task assigned twice")
	}
	if err := p.AddIterationTask(ctx, "b", "other-project", "1"); err != nil {
		t.Fatal(err)
	}
	ids, err := p.ListIterationTasks(ctx, "a", "project")
	if err != nil || len(ids) != 1 || ids[0] != "1" {
		t.Fatalf("%v %v", ids, err)
	}
}
