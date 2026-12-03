package application

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSearchPaginationAndBounds(t *testing.T) {
	root := t.TempDir()
	ctx := context.Background()
	p := []byte("schemaVersion: 1\nid: demo\nname: Demo\nobjective: test\ntechnology: {}\nconstraints: []\niterations:\n  - id: core\n    name: Core\n    dependencies: []\n")
	if _, e := Init(ctx, root, p); e != nil {
		t.Fatal(e)
	}
	design := []byte("## Search\n<!-- pcm:section=search -->\n" + strings.Repeat("中文", 300) + " Needle matching\n")
	tasks := []byte("schemaVersion: 1\niterationId: core\ntasks:\n  - id: A\n    title: Needle\n    description: searchable task\n    designRefs: []\n    acceptanceCriteria: []\n")
	if e := ImportModule(ctx, root, "core", design, tasks); e != nil {
		t.Fatal(e)
	}
	first, e := Search(ctx, root, "needle", "", 1, "")
	if e != nil || len(first.Items) != 1 || first.NextCursor == nil {
		t.Fatalf("first: %+v %v", first, e)
	}
	second, e := Search(ctx, root, "needle", "", 1, *first.NextCursor)
	if e != nil || len(second.Items) != 1 || second.NextCursor != nil || first.Items[0].ID == second.Items[0].ID {
		t.Fatalf("second: %+v %v", second, e)
	}
	if _, e = Search(ctx, root, "other", "", 1, *first.NextCursor); e == nil {
		t.Fatal("cursor filter accepted")
	}
	for _, x := range append(first.Items, second.Items...) {
		if len([]rune(x.Snippet)) > 160 {
			t.Fatalf("snippet too long: %d", len([]rune(x.Snippet)))
		}
	}
}
func TestIncrementalContextManifest(t *testing.T) {
	root := t.TempDir()
	ctx := context.Background()
	p := []byte("schemaVersion: 1\nid: demo\nname: Demo\nobjective: test\ntechnology: {}\nconstraints: []\niterations:\n  - id: core\n    name: Core\n    dependencies: []\n")
	if _, e := Init(ctx, root, p); e != nil {
		t.Fatal(e)
	}
	design := []byte("## A\n<!-- pcm:section=a -->\nbody\n")
	tasks := []byte("schemaVersion: 1\niterationId: core\ntasks:\n  - id: A\n    title: A\n    description: body\n    designRefs:\n      - iteration: core\n        section: a\n    acceptanceCriteria: []\n")
	if e := ImportModule(ctx, root, "core", design, tasks); e != nil {
		t.Fatal(e)
	}
	full, e := BuildContext(ctx, root, "A", 10000)
	if e != nil {
		t.Fatal(e)
	}
	raw := fmt.Sprintf(`{"schemaVersion":1,"sections":[{"iteration":"core","section":"a","hash":%q}]}`, full.Sections[0].Hash)
	known, e := ReadManifest(strings.NewReader(raw))
	if e != nil {
		t.Fatal(e)
	}
	inc, e := BuildContextIncremental(ctx, root, "A", 10000, known)
	if e != nil || inc.Sections[0].Content != "" || len(inc.Omitted) != 1 || inc.ContextHash != full.ContextHash {
		t.Fatalf("incremental: %+v %v", inc, e)
	}
	if e = os.WriteFile(filepath.Join(root, ".project/iterations/core/design.md"), []byte(strings.Replace(string(design), "body", "changed", 1)), 0600); e != nil {
		t.Fatal(e)
	}
	inc, e = BuildContextIncremental(ctx, root, "A", 10000, known)
	if e != nil || inc.Sections[0].Content == "" || len(inc.Omitted) != 0 {
		t.Fatalf("changed: %+v %v", inc, e)
	}
	duplicate := fmt.Sprintf(`{"schemaVersion":1,"sections":[{"iteration":"core","section":"a","hash":%q},{"iteration":"core","section":"a","hash":%q}]}`, full.Sections[0].Hash, full.Sections[0].Hash)
	if _, e = ReadManifest(strings.NewReader(duplicate)); e == nil {
		t.Fatal("duplicate accepted")
	}
	if _, e = ReadManifest(strings.NewReader(raw + strings.Repeat(" ", 1<<20))); e == nil {
		t.Fatal("oversize accepted")
	}
}
