package application

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"mpcm/internal/repository"
)

func updateFixture(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	ctx := context.Background()
	project := []byte("schemaVersion: 1\nid: demo\nname: Demo\nobjective: test\ntechnology: {}\nconstraints: []\niterations:\n  - id: core\n    name: Core\n    dependencies: []\n")
	tasks := []byte("schemaVersion: 1\niterationId: core\ntasks:\n  - id: A\n    title: A\n    description: body\n    designRefs: []\n    acceptanceCriteria: [works]\n  - id: B\n    title: B\n    description: body\n    designRefs: []\n    acceptanceCriteria: [works]\n")
	if _, err := Init(ctx, root, project); err != nil {
		t.Fatal(err)
	}
	if err := ImportModule(ctx, root, "core", []byte("## X\n<!-- pcm:section=x -->\n"), tasks); err != nil {
		t.Fatal(err)
	}
	return root
}
func testEvidence(hash string, passed bool, exit int) []byte {
	return []byte(fmt.Sprintf("schemaVersion: 1\ncontextHash: %s\ncodeRevision: test\nchecks:\n  - criterion: works\n    passed: %t\n    evidence: observed\ntests:\n  - command: test\n    exitCode: %d\n    summary: executed\n", hash, passed, exit))
}
func TestUpdateVersionEvidenceAndTransitions(t *testing.T) {
	root := updateFixture(t)
	ctx := context.Background()
	claim, err := Claim(ctx, root, "A", "actor", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	req := UpdateRequest{ID: "A", Status: "review", Version: claim.Version, Actor: "actor", SessionID: claim.SessionID, Evidence: testEvidence(claim.ContextHash, true, 0)}
	stale := req
	stale.Version--
	if _, err = UpdateTasks(ctx, root, []UpdateRequest{stale}); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale version: %v", err)
	}
	bad := req
	bad.Evidence = []byte("not: valid\n")
	if _, err = UpdateTasks(ctx, root, []UpdateRequest{bad}); err == nil {
		t.Fatal("invalid evidence accepted")
	}
	bad.Evidence = testEvidence(claim.ContextHash, false, 0)
	if _, err = UpdateTasks(ctx, root, []UpdateRequest{bad}); err != nil {
		t.Fatal(err)
	}
	complete := UpdateRequest{ID: "A", Status: "completed", Version: 3, Actor: "actor", SessionID: claim.SessionID}
	if _, err = UpdateTasks(ctx, root, []UpdateRequest{complete}); err == nil {
		t.Fatal("failed check accepted")
	}
	back := UpdateRequest{ID: "A", Status: "running", Version: 3, Actor: "actor", SessionID: claim.SessionID}
	if _, err = UpdateTasks(ctx, root, []UpdateRequest{back}); err != nil {
		t.Fatal(err)
	}
	req.Version = 4
	if _, err = UpdateTasks(ctx, root, []UpdateRequest{req}); err != nil {
		t.Fatal(err)
	}
	detail, err := GetTask(ctx, root, "A")
	if err != nil || detail.Status != "review" || detail.Version != 5 || detail.State.Evidence == nil {
		t.Fatalf("persisted review: %+v %v", detail, err)
	}
	complete.Version = 5
	if _, err = UpdateTasks(ctx, root, []UpdateRequest{complete}); err != nil {
		t.Fatal(err)
	}
	detail, err = GetTask(ctx, root, "A")
	if err != nil || detail.Status != "completed" || detail.State.Evidence == nil {
		t.Fatalf("persisted completion: %+v %v", detail, err)
	}
}

// 构造日志已落盘、首个文件已替换的中断现场，再从应用层读取触发恢复。
func TestInterruptedBatchRecoversTaskStates(t *testing.T) {
	root := updateFixture(t)
	ctx := context.Background()
	a, err := Claim(ctx, root, "A", "actor", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	b, err := Claim(ctx, root, "B", "actor", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	type entry struct {
		Path    string  `json:"path"`
		OldHash *string `json:"oldHash"`
		NewHash string  `json:"newHash"`
		Data    []byte  `json:"data"`
	}
	journal := struct {
		Version int     `json:"version"`
		Files   []entry `json:"files"`
	}{Version: 1}
	for _, id := range []string{"A", "B"} {
		path := repository.TaskPath(root, "core", id)
		old, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		newData := []byte(strings.Replace(string(old), "status: running", "status: pending", 1))
		newData = []byte(strings.Replace(string(newData), "version: 2", "version: 3", 1))
		if string(newData) == string(old) {
			t.Fatal("fixture unchanged")
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			t.Fatal(err)
		}
		h := repository.Hash(old)
		journal.Files = append(journal.Files, entry{rel, &h, repository.Hash(newData), newData})
	}
	data, err := json.Marshal(journal)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(root, ".project", "operation.json"), data, 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(repository.TaskPath(root, "core", "A"), journal.Files[0].Data, 0600); err != nil {
		t.Fatal(err)
	}
	page, err := ListTasks(ctx, root, "core", "", 50, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 2 || page.Items[0].Status != "pending" || page.Items[1].Status != "pending" || page.Items[0].Version != 3 || page.Items[1].Version != 3 {
		t.Fatalf("batch recovery: %+v, claims %+v %+v", page, a, b)
	}
	if _, err = os.Stat(filepath.Join(root, ".project", "operation.json")); !os.IsNotExist(err) {
		t.Fatalf("journal remains: %v", err)
	}
}
