package application

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"mpcm/internal/output"
	"mpcm/internal/repository"
)

func TestContextDependenciesDedupBudgetAndHash(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	project := []byte("schemaVersion: 1\nid: demo\nname: Demo\nobjective: original\ntechnology: {language: Go}\nconstraints: [safe]\niterations:\n  - id: core\n    name: Core\n    dependencies: []\n")
	design := []byte("## Shared\n<!-- pcm:section=shared -->\n共同设计\n\n## Dependency\n<!-- pcm:section=dep -->\n依赖设计\n\n## Own\n<!-- pcm:section=own -->\n任务设计\n")
	tasks := []byte("schemaVersion: 1\niterationId: core\ntasks:\n  - id: A\n    title: A\n    description: dependency\n    designRefs:\n      - iteration: core\n        section: shared\n      - iteration: core\n        section: dep\n    acceptanceCriteria: []\n  - id: B\n    title: B\n    description: target\n    dependencies: [A]\n    designRefs:\n      - iteration: core\n        section: shared\n      - iteration: core\n        section: own\n    acceptanceCriteria: []\n")
	if _, err := Init(ctx, root, project); err != nil {
		t.Fatal(err)
	}
	if err := ImportModule(ctx, root, "core", design, tasks); err != nil {
		t.Fatal(err)
	}
	result, err := BuildContext(ctx, root, "B", 100000)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Sections) != 3 || result.Sections[0].Section != "shared" || strings.Join(result.Sections[0].TaskIDs, ",") != "B,A" || result.Sections[2].Section != "dep" || !strings.Contains(result.Sections[2].Content, "依赖设计") {
		t.Fatalf("sections: %+v", result.Sections)
	}
	var buf bytes.Buffer
	if err = output.Write(&buf, output.Response{OK: true, Data: result}); err != nil {
		t.Fatal(err)
	}
	estimated := result.Budget["estimated"].(int)
	if estimated != buf.Len() {
		t.Fatalf("estimate %d actual %d", estimated, buf.Len())
	}
	_, err = BuildContext(ctx, root, "B", 1)
	var budget *BudgetError
	if !errors.As(err, &budget) || budget.Required <= budget.Limit {
		t.Fatalf("budget: %v", err)
	}
	// 运行状态变化不影响上下文哈希。
	dep, _, err := repository.ReadTask(root, "core", "A")
	if err != nil {
		t.Fatal(err)
	}
	dep.State.Status = "completed"
	dep.State.Version++
	if err = repository.WriteTask(root, dep); err != nil {
		t.Fatal(err)
	}
	after, err := BuildContext(ctx, root, "B", 100000)
	if err != nil || after.ContextHash != result.ContextHash {
		t.Fatalf("state changed hash: %s %v", after.ContextHash, err)
	}
	claim, err := Claim(ctx, root, "B", "actor", time.Hour)
	if err != nil || claim.ContextHash != after.ContextHash {
		t.Fatalf("claim hash: %+v %v", claim, err)
	}
	path := filepath.Join(root, ".project", "iterations", "core", "design.md")
	if err = os.WriteFile(path, bytes.Replace(design, []byte("依赖设计"), []byte("变更设计"), 1), 0600); err != nil {
		t.Fatal(err)
	}
	changed, err := BuildContext(ctx, root, "B", 100000)
	if err != nil || changed.ContextHash == claim.ContextHash {
		t.Fatalf("design hash unchanged: %s %v", changed.ContextHash, err)
	}
	evidence := []byte("schemaVersion: 1\ncontextHash: " + claim.ContextHash + "\ncodeRevision: test\nchecks: []\ntests:\n  - command: test\n    exitCode: 0\n    summary: passed\n")
	_, err = UpdateTasks(ctx, root, []UpdateRequest{{ID: "B", Status: "review", Version: claim.Version, Actor: "actor", SessionID: claim.SessionID, Evidence: evidence}})
	if err != nil {
		t.Fatal(err)
	}
	_, err = UpdateTasks(ctx, root, []UpdateRequest{{ID: "B", Status: "completed", Version: claim.Version + 1, Actor: "actor", SessionID: claim.SessionID}})
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("changed design completed: %v", err)
	}
	// 缺失章节不可被静默忽略。
	if err = os.WriteFile(path, bytes.Replace(design, []byte("pcm:section=dep"), []byte("pcm:section=gone"), 1), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = BuildContext(ctx, root, "B", 100000); err == nil {
		t.Fatal("missing reference accepted")
	}
	if err = os.WriteFile(path, design, 0600); err != nil {
		t.Fatal(err)
	}
	projectPath := filepath.Join(root, ".project", "project.yaml")
	if err = os.WriteFile(projectPath, bytes.Replace(project, []byte("objective: original"), []byte("objective: revised"), 1), 0600); err != nil {
		t.Fatal(err)
	}
	revised, err := BuildContext(ctx, root, "B", 100000)
	if err != nil || revised.ContextHash == claim.ContextHash {
		t.Fatalf("project hash unchanged: %s %v", revised.ContextHash, err)
	}
}
