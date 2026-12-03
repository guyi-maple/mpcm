package provider

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestConnectPreservesSelectionOnFailure(t *testing.T) {
	root := t.TempDir()
	ctx := context.Background()
	if err := Connect(ctx, root, "file", nil, nil, false); err != nil {
		t.Fatal(err)
	}
	if err := Connect(ctx, root, "ones.cn", nil, nil, false); err == nil {
		t.Fatal("missing ONES config accepted")
	}
	if got, err := Selected(root); err != nil || got != "file" {
		t.Fatalf("selection %q %v", got, err)
	}
	if err := os.WriteFile(filepath.Join(root, ".mpcm-local", "provider"), []byte("invalid"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Selected(root); err == nil {
		t.Fatal("invalid provider silently accepted")
	}
}
