package designstore

import (
	"context"
	"mpcm/internal/core"
	"os"
	"path/filepath"
	"testing"
)

func TestRoundTripAndInvalidFile(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "design.yaml")
	s := Store{Path: path}
	if _, err := s.Get(ctx); err == nil {
		t.Fatal("missing design accepted")
	}
	want := core.Design{Overview: "overview", Sections: map[string]string{"api": "details"}}
	if err := s.Put(ctx, want); err != nil {
		t.Fatal(err)
	}
	got, err := (Store{Path: path}).Get(ctx)
	if err != nil || got.Overview != "overview" || got.Sections["api"] != "details" {
		t.Fatalf("%+v %v", got, err)
	}
	if err = os.WriteFile(path, []byte("unknown: value\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Get(ctx); err == nil {
		t.Fatal("invalid design accepted")
	}
}
