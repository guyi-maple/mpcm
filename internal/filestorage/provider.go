// Package filestorage implements project storage using local YAML files.
package filestorage

import (
	"context"
	"mpcm/internal/core"
	"mpcm/internal/designrefs"
	"mpcm/internal/designstore"
	"path/filepath"
)

type Provider struct{ Dir string }

var _ core.StorageProvider = Provider{}

func (p Provider) GetDesign(ctx context.Context) (core.Design, error) {
	return (designstore.Store{Path: filepath.Join(p.Dir, "design.yaml")}).Get(ctx)
}
func (p Provider) PutDesign(ctx context.Context, d core.Design) error {
	return core.NotApplied((designstore.Store{Path: filepath.Join(p.Dir, "design.yaml")}).Put(ctx, d))
}
func (p Provider) GetReferences(ctx context.Context, namespace, id string) ([]string, bool, error) {
	return (designrefs.Store{Path: filepath.Join(p.Dir, "designrefs.yaml")}).Get(ctx, namespace, id)
}
func (p Provider) PutReferences(ctx context.Context, namespace, id string, refs []string) error {
	return core.NotApplied((designrefs.Store{Path: filepath.Join(p.Dir, "designrefs.yaml")}).Put(ctx, namespace, id, refs))
}
