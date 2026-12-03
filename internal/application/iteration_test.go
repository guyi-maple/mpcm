package application

import (
	"context"
	"mpcm/internal/provider/ones"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCreateIteration(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	project := []byte("schemaVersion: 1\nid: demo\nname: Demo\nobjective: test\ntechnology: {}\nconstraints: []\niterations: []\n")
	if _, err := Init(ctx, root, project); err != nil {
		t.Fatal(err)
	}
	if err := CreateIteration(ctx, root, "sprint1", "Sprint 1"); err != nil {
		t.Fatal(err)
	}
	if err := Validate(ctx, root); err != nil {
		t.Fatal(err)
	}
	if err := CreateIteration(ctx, root, "sprint1", "duplicate"); err == nil {
		t.Fatal("duplicate iteration accepted")
	}
	if err := CreateIteration(ctx, root, "../bad", "bad"); err == nil {
		t.Fatal("invalid ID accepted")
	}
}

func TestValidateParentAcrossTaskFiles(t *testing.T) {
	for _, tc := range []struct{ name, parent, want string }{
		{"same iteration", "A", ""},
		{"missing parent", "missing", "unresolved parent"},
		{"different iteration", "C", "same iteration"},
		{"parent is child", "D", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			root := t.TempDir()
			project := []byte("schemaVersion: 1\nid: demo\nname: Demo\nobjective: test\ntechnology: {}\nconstraints: []\niterations:\n  - {id: one, name: One, dependencies: []}\n  - {id: two, name: Two, dependencies: []}\n")
			if _, err := Init(ctx, root, project); err != nil {
				t.Fatal(err)
			}
			item := func(id, parent string) string {
				x := "  - id: " + id + "\n    title: task\n    description: body\n    designRefs: []\n    acceptanceCriteria: []\n"
				if parent != "" {
					x += "    parentId: " + parent + "\n"
				}
				return x
			}
			one := []byte("schemaVersion: 1\niterationId: one\ntasks:\n" + item("A", "") + item("B", "") + item("D", "A"))
			two := []byte("schemaVersion: 1\niterationId: two\ntasks:\n" + item("C", ""))
			design := []byte("# Design\n")
			if err := ImportModule(ctx, root, "one", design, one); err != nil {
				t.Fatal(err)
			}
			if err := ImportModule(ctx, root, "two", design, two); err != nil {
				t.Fatal(err)
			}
			if tc.parent != "" {
				path := filepath.Join(root, ".project", "iterations", "one", "task-B.yaml")
				data, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				data = append(data, []byte("parentId: "+tc.parent+"\n")...)
				if err := os.WriteFile(path, data, 0600); err != nil {
					t.Fatal(err)
				}
			}
			err := Validate(ctx, root)
			if tc.want == "" && err != nil {
				t.Fatal(err)
			}
			if tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)) {
				t.Fatalf("got %v, want %s", err, tc.want)
			}
		})
	}
}

func TestBindIteration(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	project := []byte("schemaVersion: 1\nid: demo\nname: Demo\nobjective: test\ntechnology: {}\nconstraints: []\niterations: []\n")
	if _, err := Init(ctx, root, project); err != nil {
		t.Fatal(err)
	}
	if err := CreateIteration(ctx, root, "sprint1", "Sprint 1"); err != nil {
		t.Fatal(err)
	}
	if err := BindIteration(ctx, root, "missing", "p1", "s1"); err == nil {
		t.Fatal("missing iteration accepted")
	}
	if err := BindIteration(ctx, root, "sprint1", "p1", "s1"); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(root, ".project", "iterations", "sprint1", "provider.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "iterationId: s1") || !strings.Contains(string(b), "projectId: p1") {
		t.Fatalf("unexpected binding: %s", b)
	}
	if err := BindIteration(ctx, root, "sprint1", "p1", "s2"); err == nil {
		t.Fatal("replacement binding accepted")
	}
}

func TestImportRemoteTasks(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	if _, err := Init(ctx, root, []byte("schemaVersion: 1\nid: demo\nname: Demo\nobjective: test\ntechnology: {}\nconstraints: []\niterations: []\n")); err != nil {
		t.Fatal(err)
	}
	if err := CreateIteration(ctx, root, "it", "Iteration"); err != nil {
		t.Fatal(err)
	}
	tasks := []ones.SprintTask{{ID: "A", Title: "A"}, {ID: "B", Title: "B", ParentID: "A"}, {ID: "C", Title: "C", ParentID: "B"}, {ID: "E", Title: "E", ParentID: "external"}}
	if err := ImportRemoteTasks(ctx, root, "it", tasks); err != nil {
		t.Fatal(err)
	}
	if err := Validate(ctx, root); err != nil {
		t.Fatal(err)
	}
	got, err := GetTask(ctx, root, "C")
	if err != nil || got.Task.ParentID != "B" {
		t.Fatalf("task: %+v, %v", got, err)
	}
	if err := ImportRemoteTasks(ctx, root, "it", tasks); err != nil {
		t.Fatal(err)
	}
	external, err := GetTask(ctx, root, "E")
	if err != nil || external.Task.RemoteParentID != "external" || external.Task.ParentID != "" {
		t.Fatalf("external parent: %+v %v", external, err)
	}
	tasks[0].Title = "updated"
	tasks = append(tasks, ones.SprintTask{ID: "D", Title: "new", ParentID: "C"})
	if err := ImportRemoteTasks(ctx, root, "it", tasks); err != nil {
		t.Fatal(err)
	}
	got, err = GetTask(ctx, root, "A")
	if err != nil || got.Task.Title != "updated" {
		t.Fatalf("updated task: %+v, %v", got, err)
	}
}

func TestImportRemoteDependencies(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	if _, err := Init(ctx, root, []byte("schemaVersion: 1\nid: demo\nname: Demo\nobjective: test\ntechnology: {}\nconstraints: []\niterations: []\n")); err != nil {
		t.Fatal(err)
	}
	if err := CreateIteration(ctx, root, "it", "Iteration"); err != nil {
		t.Fatal(err)
	}
	remote := []ones.SprintTask{{ID: "A", Title: "A", DependenciesKnown: true, Dependencies: []string{"B"}}, {ID: "B", Title: "B", DependenciesKnown: true, Dependencies: []string{}}}
	if err := ImportRemoteTasks(ctx, root, "it", remote); err != nil {
		t.Fatal(err)
	}
	got, err := GetTask(ctx, root, "A")
	if err != nil || len(got.Task.Dependencies) != 1 || got.Task.Dependencies[0] != "B" {
		t.Fatalf("%+v %v", got, err)
	}
	remote[0].Dependencies = []string{}
	if err := ImportRemoteTasks(ctx, root, "it", remote); err != nil {
		t.Fatal(err)
	}
	got, err = GetTask(ctx, root, "A")
	if err != nil || len(got.Task.Dependencies) != 0 {
		t.Fatalf("%+v %v", got, err)
	}
}
