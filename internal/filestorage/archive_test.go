package filestorage

import (
	"context"
	"mpcm/internal/core"
	"testing"
)

func TestArchiveSnapshotIsImmutable(t *testing.T) {
	p := Provider{Dir: t.TempDir()}
	ctx := context.Background()
	a := core.IterationArchive{Iteration: core.Iteration{ID: "id", Name: "N", State: "active"}, Overview: "overview"}
	if err := p.SaveIterationArchive(ctx, a); err != nil {
		t.Fatal(err)
	}
	if err := p.SaveIterationArchive(ctx, a); err != nil {
		t.Fatal(err)
	}
	a.Overview = "changed"
	if err := p.SaveIterationArchive(ctx, a); err == nil {
		t.Fatal("archive replaced")
	}
}

func TestArchiveSnapshotCanBeReadForRecovery(t *testing.T) {
	p := Provider{Dir: t.TempDir()}
	ctx := context.Background()
	a := core.IterationArchive{Iteration: core.Iteration{ID: "i", Name: "iteration", State: "active"}, Overview: "overview", Changes: []core.FeatureChange{{TaskID: "t", Title: "title"}}}
	if err := p.SaveIterationArchive(ctx, a); err != nil {
		t.Fatal(err)
	}
	got, err := p.GetIterationArchive(ctx, "i")
	if err != nil || got.Overview != "overview" || len(got.Changes) != 1 || got.Changes[0].TaskID != "t" {
		t.Fatalf("%+v %v", got, err)
	}
	if _, err = p.GetIterationArchive(ctx, "missing"); err == nil {
		t.Fatal("missing archive accepted")
	}
}

func TestArchivePhaseCASAndRetry(t *testing.T) {
	ctx := context.Background()
	p := Provider{Dir: t.TempDir()}
	if err := p.AdvanceArchivePhase(ctx, "i", "", core.ArchiveFrozen); err != nil {
		t.Fatal(err)
	}
	if err := p.AdvanceArchivePhase(ctx, "i", "", core.ArchiveFrozen); err != nil {
		t.Fatal(err)
	}
	if err := p.AdvanceArchivePhase(ctx, "i", core.ArchiveFrozen, core.ArchiveSourcesCleaned); err == nil {
		t.Fatal("skipped step")
	}
	if err := p.AdvanceArchivePhase(ctx, "i", core.ArchiveFrozen, core.ArchiveSnapshotSaved); err != nil {
		t.Fatal(err)
	}
	if err := p.AdvanceArchivePhase(ctx, "i", core.ArchiveFrozen, core.ArchiveTasksArchived); err == nil {
		t.Fatal("stale phase accepted")
	}
}

func TestReadArchivePhase(t *testing.T) {
	p := Provider{Dir: t.TempDir()}
	ctx := context.Background()
	phase, err := p.GetArchivePhase(ctx, "i")
	if err != nil || phase != "" {
		t.Fatalf("%q %v", phase, err)
	}
	if err = p.AdvanceArchivePhase(ctx, "i", "", core.ArchiveFrozen); err != nil {
		t.Fatal(err)
	}
	phase, err = p.GetArchivePhase(ctx, "i")
	if err != nil || phase != core.ArchiveFrozen {
		t.Fatalf("%q %v", phase, err)
	}
}
