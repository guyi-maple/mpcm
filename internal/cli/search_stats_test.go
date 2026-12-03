package cli

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"mpcm/internal/application"
)

func TestIncrementalConfirmationAndOutputStats(t *testing.T) {
	root := t.TempDir()
	p := []byte("schemaVersion: 1\nid: demo\nname: Demo\nobjective: test\ntechnology: {}\nconstraints: []\niterations:\n  - id: core\n    name: Core\n    dependencies: []\n")
	tasks := []byte("schemaVersion: 1\niterationId: core\ntasks:\n  - id: A\n    title: A\n    description: body\n    designRefs: []\n    acceptanceCriteria: []\n")
	if _, err := application.Init(context.Background(), root, p); err != nil {
		t.Fatal(err)
	}
	if err := application.ImportModule(context.Background(), root, "core", []byte("## Test\n<!-- pcm:section=x -->\n"), tasks); err != nil {
		t.Fatal(err)
	}
	var out, diag bytes.Buffer
	code := ExecuteWithInput([]string{"--root", root, "task", "context", "A", "--reuse-known"}, strings.NewReader(""), &out, &diag)
	if code == 0 || !strings.Contains(diag.String(), "provided together") {
		t.Fatalf("confirmation: %d %s", code, diag.String())
	}
	out.Reset()
	diag.Reset()
	code = ExecuteWithInput([]string{"--root", root, "--format", "json", "task", "get", "A"}, strings.NewReader(""), &out, &diag)
	if code != 0 {
		t.Fatal(diag.String())
	}
	expected := out.Len()
	out.Reset()
	diag.Reset()
	code = ExecuteWithInput([]string{"--root", root, "--format", "json", "stats"}, strings.NewReader(""), &out, &diag)
	if code != 0 || !strings.Contains(out.String(), `"command":"mpcm task get"`) {
		t.Fatalf("stats: %s %s", out.String(), diag.String())
	}
	metrics, err := application.ReadOutputStats(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, item := range metrics.Items {
		if item.Command == "mpcm task get" {
			found = true
			if item.Bytes != int64(expected) || item.EstimatedTokens != item.Bytes {
				t.Fatalf("measurement: %+v", item)
			}
		}
	}
	if !found {
		t.Fatal("missing output measurement")
	}
	raw, err := os.ReadFile(filepath.Join(root, ".project", "locks", "output-stats.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(raw, []byte("description")) || bytes.Contains(raw, []byte("body")) {
		t.Fatalf("stored output body: %s", raw)
	}
}
