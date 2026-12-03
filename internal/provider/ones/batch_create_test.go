package ones

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

func TestBatchCreateReceiptAndUnknownOutcome(t *testing.T) {
	plan := []byte("schemaVersion: 1\niterationId: it\ntasks:\n  - id: child\n    parentId: parent\n    title: Child\n    description: child\n    designRefs: []\n    acceptanceCriteria: []\n  - id: parent\n    title: Parent\n    description: parent\n    designRefs: []\n    acceptanceCriteria: []\n")
	receipt := filepath.Join(t.TempDir(), "receipt.json")
	calls := 0
	create := func(_ context.Context, _, _, title, _, parent string) (json.RawMessage, error) {
		calls++
		if title == "Child" {
			if parent != "remoteParent" {
				t.Fatalf("parent: %s", parent)
			}
			return nil, fmt.Errorf("timeout")
		}
		return json.RawMessage(`{"id":"remoteParent"}`), nil
	}
	got, err := batchCreateTasks(context.Background(), "", "project", "sprint", receipt, plan, create)
	if err == nil || got.Created["parent"] != "remoteParent" || got.InFlight != "child" || calls != 2 {
		t.Fatalf("%+v %v calls=%d", got, err, calls)
	}
	_, err = batchCreateTasks(context.Background(), "", "project", "sprint", receipt, plan, create)
	if err == nil || !strings.Contains(err.Error(), "unknown") || calls != 2 {
		t.Fatalf("%v calls=%d", err, calls)
	}
}
func TestBatchCreateIdempotent(t *testing.T) {
	plan := []byte("schemaVersion: 1\niterationId: it\ntasks:\n  - id: A\n    title: A\n    description: body\n    designRefs: []\n    acceptanceCriteria: []\n")
	receipt := filepath.Join(t.TempDir(), "receipt.json")
	calls := 0
	create := func(context.Context, string, string, string, string, string) (json.RawMessage, error) {
		calls++
		return json.RawMessage(`{"id":"remoteA"}`), nil
	}
	for i := 0; i < 2; i++ {
		got, err := batchCreateTasks(context.Background(), "", "project", "sprint", receipt, plan, create)
		if err != nil || got.Created["A"] != "remoteA" {
			t.Fatalf("%+v %v", got, err)
		}
	}
	if calls != 1 {
		t.Fatalf("created %d times", calls)
	}
	_, err := batchCreateTasks(context.Background(), "", "project", "other", receipt, plan, create)
	if err == nil {
		t.Fatal("receipt target changed")
	}
}
