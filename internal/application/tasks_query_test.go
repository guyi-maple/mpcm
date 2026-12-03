package application

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"mpcm/internal/repository"
)

func TestFileQueriesAndNextAcrossPages(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	project := []byte("schemaVersion: 1\nid: demo\nname: Demo\nobjective: test\ntechnology: {}\nconstraints: []\niterations:\n  - id: a\n    name: A\n    dependencies: []\n  - id: a-1\n    name: B\n    dependencies: [a]\n")
	if _, err := Init(ctx, root, project); err != nil {
		t.Fatal(err)
	}
	design := []byte("## Task\n<!-- pcm:section=task -->\nbody\n")
	var input string
	input = "schemaVersion: 1\niterationId: a\ntasks:\n"
	for i := 0; i < 201; i++ {
		input += fmt.Sprintf("  - id: T%03d\n    title: Task %d\n    description: body\n    priority: low\n    designRefs: []\n    acceptanceCriteria: []\n", i, i)
	}
	if err := ImportModule(ctx, root, "a", design, []byte(input)); err != nil {
		t.Fatal(err)
	}
	other := "schemaVersion: 1\niterationId: a-1\ntasks:\n  - id: Z\n    title: High\n    description: body\n    priority: high\n    designRefs: []\n    acceptanceCriteria: []\n  - id: DEP\n    title: Dependent\n    description: body\n    dependencies: [Z]\n    designRefs: []\n    acceptanceCriteria: []\n  - id: REF\n    title: Missing ref\n    description: body\n    designRefs:\n      - iteration: a\n        section: absent\n    acceptanceCriteria: []\n"
	if err := ImportModule(ctx, root, "a-1", design, []byte(other)); err != nil {
		t.Fatal(err)
	}
	p, _, err := ReadProject(ctx, root)
	if err != nil || len(p.Modules) != 2 || p.Modules[1].Dependencies[0] != "a" {
		t.Fatalf("project: %+v %v", p, err)
	}
	var ids []string
	cursor := ""
	for {
		page, err := ListTasks(ctx, root, "", "", 50, cursor)
		if err != nil {
			t.Fatal(err)
		}
		for _, item := range page.Items {
			ids = append(ids, item.ID)
		}
		if page.NextCursor == nil {
			break
		}
		cursor = *page.NextCursor
	}
	if len(ids) != 204 || ids[200] != "T200" || ids[201] != "DEP" || ids[203] != "Z" {
		t.Fatalf("pagination: %d %v", len(ids), ids)
	}
	if _, err := ListTasks(ctx, root, "", "", 50, "bnVsbA"); err == nil {
		t.Fatal("invalid cursor accepted")
	}
	page, err := ListTasks(ctx, root, "a-1", "pending", 50, "")
	if err != nil || len(page.Items) != 3 {
		t.Fatalf("filter: %+v %v", page, err)
	}
	detail, err := GetTask(ctx, root, "DEP")
	if err != nil || len(detail.Task.Dependencies) != 1 || detail.Module != "a-1" {
		t.Fatalf("get: %+v %v", detail, err)
	}
	next, err := NextTasks(ctx, root, "", 1)
	if err != nil || len(next.Items) != 1 || next.Items[0].ID != "Z" || next.BlockedReasons["dependencies"] != 1 || next.BlockedReasons["references"] != 1 {
		t.Fatalf("next: %+v %v", next, err)
	}
	status, err := Status(ctx, root)
	if err != nil || status.Total != 204 || status.Pending != 204 || status.Modules[0].Ready != 201 || status.Modules[1].Ready != 1 {
		t.Fatalf("status: %+v %v", status, err)
	}
	task, _, err := repository.ReadTask(root, "a-1", "Z")
	if err != nil {
		t.Fatal(err)
	}
	task.State.Status = "completed"
	task.State.Version++
	if err = repository.WriteTask(root, task); err != nil {
		t.Fatal(err)
	}
	next, err = NextTasks(ctx, root, "a-1", 5)
	if err != nil || len(next.Items) != 1 || next.Items[0].ID != "DEP" {
		t.Fatalf("dependency: %+v %v", next, err)
	}
	status, err = Status(ctx, root)
	if err != nil || status.Completed != 1 || status.Pending != 203 || status.Modules[1].Completed != 1 {
		t.Fatalf("updated status: %+v %v", status, err)
	}
	// 查询和状态更新都必须只使用项目文件，不创建数据库。
	err = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && (filepath.Ext(path) == ".db" || filepath.Ext(path) == ".sqlite") {
			t.Errorf("unexpected database %s", path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
