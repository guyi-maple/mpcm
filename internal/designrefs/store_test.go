package designrefs

import (
	"context"
	"path/filepath"
	"testing"
)

func TestNamespaceAndEmptyReferences(t *testing.T) {
	s := Store{Path: filepath.Join(t.TempDir(), "refs.yaml")}
	ctx := context.Background()
	if err := s.Put(ctx, "yaml:a", "1", []string{"section"}); err != nil {
		t.Fatal(err)
	}
	if err := s.Put(ctx, "ones:b", "1", nil); err != nil {
		t.Fatal(err)
	}
	a, found, err := s.Get(ctx, "yaml:a", "1")
	if err != nil || !found || len(a) != 1 || a[0] != "section" {
		t.Fatalf("%v %v %v", a, found, err)
	}
	b, found, err := s.Get(ctx, "ones:b", "1")
	if err != nil || !found || len(b) != 0 {
		t.Fatalf("%v %v %v", b, found, err)
	}
	_, found, err = s.Get(ctx, "other", "1")
	if err != nil || found {
		t.Fatalf("%v %v", found, err)
	}
}
