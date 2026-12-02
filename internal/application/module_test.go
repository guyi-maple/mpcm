package application

import (
	"context"
	"errors"
	"fmt"
	"mpcm/internal/repository"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestImportModuleAndResolveReferences(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	project := []byte("schemaVersion: 1\nid: demo\nname: Demo\nobjective: Build\ntechnology: {}\nconstraints: []\nmodules:\n  - id: a\n    name: A\n    dependencies: []\n  - id: b\n    name: B\n    dependencies: []\n")
	if _, err := Init(ctx, root, project); err != nil {
		t.Fatal(err)
	}
	a := []byte("schemaVersion: 1\nmoduleId: a\ntasks:\n  - id: A-1\n    title: A\n    description: A\n    dependencies: [B-1]\n    designRefs: [{module: b, section: api}]\n    acceptanceCriteria: []\n")
	b := []byte("schemaVersion: 1\nmoduleId: b\ntasks:\n  - id: B-1\n    title: B\n    description: B\n    designRefs: []\n    acceptanceCriteria: []\n")
	design := []byte("## 接口\n<!-- pcm:section=api -->\n正文\n")
	if err := ImportModule(ctx, root, "a", design, a); err != nil {
		t.Fatal(err)
	}
	if err := ImportModule(ctx, root, "a", design, a); err != nil {
		t.Fatal(err)
	}
	if err := Validate(ctx, root); err == nil {
		t.Fatal("未解析引用应使校验失败")
	}
	if err := ImportModule(ctx, root, "b", design, b); err != nil {
		t.Fatal(err)
	}
	if err := Validate(ctx, root); err != nil {
		t.Fatal(err)
	}
	result, err := ReadDesign(ctx, root, "b", "api", false, false)
	if err != nil || result.Section == nil || result.Section.ID != "api" || !strings.Contains(result.Content, "正文") {
		t.Fatalf("读取章节: %+v %v", result, err)
	}
	if _, err = ReadDesign(ctx, root, "b", "", false, false); err == nil {
		t.Fatal("应要求显式选择读取方式")
	}
	contextData, err := BuildContext(ctx, root, "A-1", 6000)
	if err != nil || len(contextData.Sections) != 1 || contextData.Sections[0].Section != "api" || len(contextData.Dependencies) != 1 {
		t.Fatalf("上下文: %+v %v", contextData, err)
	}
	if _, err = BuildContext(ctx, root, "A-1", 10); !errors.Is(err, ErrBudget) {
		t.Fatalf("应拒绝预算不足: %v", err)
	}
	page, err := ListTasks(ctx, root, "", "", 1, "")
	if err != nil || len(page.Items) != 1 || page.NextCursor == nil || page.Items[0].ID != "A-1" || page.Items[0].Ready {
		t.Fatalf("第一页: %+v %v", page, err)
	}
	next, err := ListTasks(ctx, root, "", "", 1, *page.NextCursor)
	if err != nil || len(next.Items) != 1 || next.Items[0].ID != "B-1" || !next.Items[0].Ready {
		t.Fatalf("第二页: %+v %v", next, err)
	}
	if _, err = ListTasks(ctx, root, "a", "", 1, *page.NextCursor); err == nil {
		t.Fatal("游标不应跨筛选条件使用")
	}
	summary, err := Status(ctx, root)
	if err != nil || summary.Total != 2 || summary.Pending != 2 || len(summary.Modules) != 2 {
		t.Fatalf("状态汇总: %+v %v", summary, err)
	}
	detail, err := GetTask(ctx, root, "A-1")
	if err != nil || detail.Task.ID != "A-1" || detail.Version != 1 {
		t.Fatalf("任务详情: %+v %v", detail, err)
	}
	if _, err = Claim(ctx, root, "B-1", "agent", time.Minute); err != nil {
		t.Fatal(err)
	}
	if _, err = ListTasks(ctx, root, "", "", 1, *page.NextCursor); err == nil {
		t.Fatal("状态变更后旧游标应失效")
	}
	if err = ImportModule(ctx, root, "b", design, b); err != nil {
		t.Fatal(err)
	}
	state, err := GetTask(ctx, root, "B-1")
	if err != nil || state.Status != "running" || state.Version != 2 {
		t.Fatalf("重复导入丢失状态: %+v %v", state, err)
	}
	session, err := repository.OpenSession(ctx, root, handlers())
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	var n int
	for _, q := range []string{"SELECT count(*) FROM task_dependencies WHERE task_id='A-1' AND dependency_id='B-1'", "SELECT count(*) FROM task_design_refs WHERE task_id='A-1' AND resolved=1", "SELECT count(*) FROM task_state WHERE status='pending'", "SELECT count(*) FROM design_sections WHERE module_id='b'"} {
		if err = session.DB.QueryRow(q).Scan(&n); err != nil || n == 0 {
			t.Fatalf("%s: %d %v", q, n, err)
		}
	}
}

func TestImportRecoveryAfterEachFile(t *testing.T) {
	for _, stop := range []int{1, 2} {
		t.Run(fmt.Sprint(stop), func(t *testing.T) {
			ctx := context.Background()
			root := t.TempDir()
			project := []byte("schemaVersion: 1\nid: demo\nname: Demo\nobjective: Build\ntechnology: {}\nconstraints: []\nmodules:\n  - id: core\n    name: Core\n    dependencies: []\n")
			if _, err := Init(ctx, root, project); err != nil {
				t.Fatal(err)
			}
			design := []byte("## Design\n<!-- pcm:section=api -->\nBody\n")
			tasks := []byte("schemaVersion: 1\nmoduleId: core\ntasks:\n  - id: T\n    title: T\n    description: T\n    designRefs: [{module: core, section: api}]\n    acceptanceCriteria: []\n")
			count := 0
			crash := errors.New("injected crash")
			err := importModule(ctx, root, "core", design, tasks, func(stage string) error {
				if stage == "file-replaced" {
					count++
					if count == stop {
						return crash
					}
				}
				return nil
			})
			if !errors.Is(err, crash) {
				t.Fatalf("注入失败: %v", err)
			}
			if err = Validate(ctx, root); err != nil {
				t.Fatalf("恢复失败: %v", err)
			}
			if err = ImportModule(ctx, root, "core", design, tasks); err != nil {
				t.Fatalf("重复导入: %v", err)
			}
		})
	}
}

func TestImportRejectsCrossModuleCycleWithoutWriting(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	project := []byte("schemaVersion: 1\nid: demo\nname: Demo\nobjective: Build\ntechnology: {}\nconstraints: []\nmodules:\n  - id: a\n    name: A\n    dependencies: []\n  - id: b\n    name: B\n    dependencies: []\n")
	if _, err := Init(ctx, root, project); err != nil {
		t.Fatal(err)
	}
	a := []byte("schemaVersion: 1\nmoduleId: a\ntasks:\n  - id: A\n    title: A\n    description: A\n    dependencies: [B]\n    designRefs: []\n    acceptanceCriteria: []\n")
	b := []byte("schemaVersion: 1\nmoduleId: b\ntasks:\n  - id: B\n    title: B\n    description: B\n    dependencies: [A]\n    designRefs: []\n    acceptanceCriteria: []\n")
	if err := ImportModule(ctx, root, "a", []byte("# A\n"), a); err != nil {
		t.Fatal(err)
	}
	if err := ImportModule(ctx, root, "b", []byte("# B\n"), b); err == nil {
		t.Fatal("应拒绝跨模块环")
	}
	if _, err := os.Stat(filepath.Join(root, ".project", "modules", "b", "tasks.yaml")); !os.IsNotExist(err) {
		t.Fatalf("无效导入不应写入定义: %v", err)
	}
}
