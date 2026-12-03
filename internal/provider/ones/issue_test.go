package ones

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFetchIssueChecksProjectAndReferences(t *testing.T) {
	client := &http.Client{Transport: transportFunc(func(r *http.Request) (*http.Response, error) {
		body := `{"jsonrpc":"2.0","id":1,"result":{"structuredContent":{"result":"SUCCESS","data":{"id":"issue1","title":"Task","project":{"id":"p1"},"descriptionText":"text"}}}}`
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	c, err := NewMCPClient("https://mcp.ones.cn/mcp", "token", client)
	if err != nil {
		t.Fatal(err)
	}
	cfg := Config{ProjectID: "p1"}
	view, err := fetchIssueCurrent(context.Background(), cfg, c, "issue1")
	if err != nil || view.Issue.Title != "Task" || view.HasDesignRefs {
		t.Fatalf("%+v %v", view, err)
	}
	c.next = 0
	cfg.ProjectID = "p2"
	if _, err := fetchIssueCurrent(context.Background(), cfg, c, "issue1"); err == nil {
		t.Fatal("different project accepted")
	}
}

func TestBuildIssueContextRejectsMissingDependencies(t *testing.T) {
	_, err := dependencyIDs(Issue{ID: "issue1"}, "dep")
	if err == nil {
		t.Fatal("missing dependency field accepted")
	}
	issue := Issue{ID: "issue1", FieldValues: []FieldValue{{ID: "dep", Value: json.RawMessage(`[]`)}}}
	ids, err := dependencyIDs(issue, "dep")
	if err != nil || len(ids) != 0 {
		t.Fatalf("%v %v", ids, err)
	}
	issue.FieldValues[0].Value = json.RawMessage(`[{"id":"x"}]`)
	if _, err := dependencyIDs(issue, "dep"); err == nil {
		t.Fatal("unknown reference format accepted")
	}
}

func TestBuildIssueContextUsesDependencySections(t *testing.T) {
	root := t.TempDir()
	home := t.TempDir()
	t.Setenv("HOME", home)
	if err := os.MkdirAll(filepath.Join(home, ".mpcm", "provider"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".mpcm", "provider", "ones-mcp.token"), []byte("token"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ConfigFile), []byte("provider: ones.cn\nmcp: {url: 'https://mcp.ones.cn/mcp'}\nprojectID: p1\nfields: {dependencies: dep, description: field002}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, ".project", "iterations", "core")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".project", "project.yaml"), []byte("schemaVersion: 1\nid: demo\nname: Demo\nobjective: test\ntechnology: {}\nconstraints: []\niterations:\n  - id: core\n    name: Core\n    dependencies: []\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "design.md"), []byte("## Shared\n<!-- pcm:section=shared -->\nbranch text\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "tasks.yaml"), []byte("schemaVersion: 1\niterationId: core\ntasks:\n  - {id: A, title: A}\n  - {id: B, title: B}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"A", "B"} {
		data := "schemaVersion: 1\niterationId: core\nid: " + id + "\ntitle: " + id + "\ndescription: body\ndesignRefs:\n  - iteration: core\n    section: shared\nacceptanceCriteria: []\nstate:\n  status: pending\n  version: 1\n  updatedAt: '2026-12-03T00:00:00Z'\n"
		if err := os.WriteFile(filepath.Join(dir, "task-"+id+".yaml"), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	desc := "description"
	statusA := "pending"
	descA := desc
	old := http.DefaultTransport
	defer func() { http.DefaultTransport = old }()
	http.DefaultTransport = transportFunc(func(r *http.Request) (*http.Response, error) {
		var req struct {
			ID     int    `json:"id"`
			Method string `json:"method"`
			Params struct {
				Name      string         `json:"name"`
				Arguments map[string]any `json:"arguments"`
			} `json:"params"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Fatal(err)
		}
		status := 200
		var result any
		switch req.Method {
		case "initialize":
			result = map[string]any{"protocolVersion": "2025-03-26"}
		case "notifications/initialized":
			status = 202
		case "tools/list":
			result = map[string]any{"tools": []any{}}
		case "tools/call":
			var data any
			switch req.Params.Name {
			case "get_issue_details":
				id := req.Params.Arguments["issueID"].(string)
				deps := []string{}
				statusID, statusName, text := "done", "开发完成", desc
				if id == "A" {
					deps = []string{"B"}
					statusID = statusA
					text = descA
					statusName = "未开始"
					if statusA == "running" {
						statusName = "开发中"
					}
					if statusA == "done" {
						statusName = "开发完成"
					}
				}
				data = map[string]any{"id": id, "title": id, "project": map[string]string{"id": "p1"}, "status": map[string]string{"id": statusID, "name": statusName}, "descriptionText": text, "fieldValues": []any{map[string]any{"fieldID": "dep", "value": deps}}}
			case "get_issue_executable_workflows":
				end, id := "running", "start"
				if statusA == "running" {
					end, id = "done", "finish"
				}
				data = []any{map[string]any{"id": id, "start": statusA, "end": end}}
			case "get_issue_status":
				data = []any{map[string]string{"id": "running", "name": "开发中"}, map[string]string{"id": "done", "name": "开发完成"}}
			case "execute_issue_workflow":
				fields := req.Params.Arguments["fieldValues"].([]any)
				descA = fields[0].(map[string]any)["value"].(string)
				if req.Params.Arguments["id"] == "start" {
					statusA = "running"
				} else {
					statusA = "done"
				}
				data = map[string]any{}
			case "update_issue":
				fields := req.Params.Arguments["fieldValues"].([]any)
				descA = fields[0].(map[string]any)["value"].(string)
				data = map[string]any{}
			default:
				t.Fatalf("unexpected tool %s", req.Params.Name)
			}
			result = map[string]any{"structuredContent": map[string]any{"result": "SUCCESS", "data": data}}

		default:
			t.Fatal(req.Method)
		}
		b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": result})
		return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(bytes.NewReader(b))}, nil
	})
	got, err := BuildIssueContext(context.Background(), root, "A", 100000)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Dependencies) != 1 || len(got.Sections) != 1 || strings.Join(got.Sections[0].TaskIDs, ",") != "A,B" || !strings.Contains(got.Sections[0].Content, "branch text") || got.ContextHash == "" {
		t.Fatalf("%+v", got)
	}
	if _, err := BuildIssueContext(context.Background(), root, "A", 1); err == nil {
		t.Fatal("budget ignored")
	}

}

func TestValidateDesignRefs(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, ".project", "iterations", "it")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "design.md"), []byte("## Design\n<!-- pcm:section=intro -->\nContent\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := ValidateDesignRefs(root, []DesignRef{{Module: "it", Section: "intro"}}); err != nil {
		t.Fatal(err)
	}
	if err := ValidateDesignRefs(root, []DesignRef{{Module: "it", Section: "missing"}}); err == nil {
		t.Fatal("missing section accepted")
	}
	if err := ValidateDesignRefs(root, []DesignRef{{Module: "../outside", Section: "intro"}}); err == nil {
		t.Fatal("unsafe reference accepted")
	}
}
