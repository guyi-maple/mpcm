package filestorage

import (
	"context"
	"mpcm/internal/core"
	"testing"
)

func TestIterationBindingsPersistAndIsolateNamespaces(t *testing.T) {
	ctx := context.Background()
	p := Provider{Dir: t.TempDir()}
	for _, id := range []string{"a", "b"} {
		if err := p.CreateIteration(ctx, core.Iteration{ID: id, Name: id, State: "active"}); err != nil {
			t.Fatal(err)
		}
	}
	bind := func(i, n, id string) error { return p.BindProviderIteration(ctx, i, n, core.ProviderIteration{ID: id}) }
	if err := bind("a", "provider1", "remote"); err != nil {
		t.Fatal(err)
	}
	if err := bind("a", "provider1", "remote"); err != nil {
		t.Fatal(err)
	}
	if err := bind("a", "provider1", "other"); err == nil {
		t.Fatal("replacement accepted")
	}
	if err := bind("b", "provider1", "remote"); err == nil {
		t.Fatal("duplicate remote accepted")
	}
	if err := bind("b", "provider2", "remote"); err != nil {
		t.Fatal(err)
	}
	if err := bind("missing", "provider1", "x"); err == nil {
		t.Fatal("missing iteration accepted")
	}
	got, found, err := (Provider{Dir: p.Dir}).GetProviderIteration(ctx, "a", "provider1")
	if err != nil || !found || got.ID != "remote" {
		t.Fatalf("%+v %v %v", got, found, err)
	}
	_, found, err = p.GetProviderIteration(ctx, "a", "provider2")
	if err != nil || found {
		t.Fatalf("wrong namespace: %v %v", found, err)
	}
}
