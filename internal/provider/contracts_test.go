package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"testing"
	"time"

	"mpcm/internal/application"
)

type contractTransport func(*http.Request) (*http.Response, error)

func (f contractTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestProviderTaskContracts(t *testing.T) {
	ctx := context.Background()
	fileRoot := t.TempDir()
	project := []byte("schemaVersion: 1\nid: demo\nname: Demo\nobjective: test\ntechnology: {}\nconstraints: []\niterations:\n  - {id: core, name: Core, dependencies: []}\n")
	if _, err := application.Init(ctx, fileRoot, project); err != nil {
		t.Fatal(err)
	}
	tasks := []byte("schemaVersion: 1\niterationId: core\ntasks:\n  - id: A\n    title: Task\n    description: body\n    designRefs: [{iteration: core, section: intro}]\n    acceptanceCriteria: []\n")
	if err := application.ImportModule(ctx, fileRoot, "core", []byte("## Intro\n<!-- pcm:section=intro -->\nBody\n"), tasks); err != nil {
		t.Fatal(err)
	}
	remote := t.TempDir()
	home := t.TempDir()
	t.Setenv("HOME", home)
	for _, d := range []string{filepath.Join(remote, ".mpcm-local"), filepath.Join(home, ".mpcm", "provider")} {
		if err := os.MkdirAll(d, 0700); err != nil {
			t.Fatal(err)
		}
	}
	for path, data := range map[string]string{filepath.Join(remote, ".mpcm-local", "provider"): "ones.cn", filepath.Join(remote, ".mpcm-provider.yaml"): "provider: ones.cn\nmcp: {url: 'https://mcp.ones.cn/mcp'}\nprojectID: p1\nfields: {dependencies: dep}\n", filepath.Join(home, ".mpcm", "provider", "ones-mcp.token"): "token"} {
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := application.Init(ctx, remote, project); err != nil {
		t.Fatal(err)
	}
	if err := application.ImportModule(ctx, remote, "core", []byte("## Intro\n<!-- pcm:section=intro -->\nBody\n"), tasks); err != nil {
		t.Fatal(err)
	}
	if err := application.BindIteration(ctx, remote, "core", "p1", "sprint1"); err != nil {
		t.Fatal(err)
	}
	status := "ready"
	old := http.DefaultTransport
	defer func() { http.DefaultTransport = old }()
	http.DefaultTransport = contractTransport(func(r *http.Request) (*http.Response, error) {
		var req struct {
			ID     int    `json:"id"`
			Method string `json:"method"`
			Params struct {
				Name string `json:"name"`
			} `json:"params"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Fatal(err)
		}
		code := 200
		var result any
		switch req.Method {
		case "initialize":
			result = map[string]any{"protocolVersion": "2025-03-26"}
		case "notifications/initialized":
			code = 202
		case "tools/list":
			result = map[string]any{"tools": []any{}}
		case "tools/call":
			switch req.Params.Name {
			case "get_project_details_by_project_id":
				result = map[string]any{"structuredContent": map[string]any{"result": "SUCCESS", "data": map[string]any{"projectID": "p1", "built_in_fields": []any{map[string]any{"fieldID": "name", "value": "Demo"}}}}}
			case "search_for_sprints":
				result = map[string]any{"structuredContent": map[string]any{"result": "SUCCESS", "data": map[string]any{"list": []any{map[string]string{"id": "sprint1", "name": "Iteration"}}}}}
			case "get_onesql_grammar_help":
				result = map[string]any{}
			case "query_issues_by_onesql":
				result = map[string]any{"structuredContent": map[string]any{"data": []any{map[string]any{"type": "item", "item": map[string]any{"uuid": "A", "field001": "Task", "field002": "body", "field011": "sprint1", "field014": nil, "field012": nil, "field005": map[string]string{"name": "待开始"}, "dep": []string{}}}}, "page_info": map[string]any{"has_next_page": false}}}
			case "get_issue_details":
				name := "待开始"
				if status == "active" {
					name = "研发中"
				}
				result = map[string]any{"structuredContent": map[string]any{"result": "SUCCESS", "data": map[string]any{"id": "A", "humanReadableKey": "MPCM-1", "title": "Task", "descriptionText": "body", "fieldValues": []any{map[string]any{"fieldID": "dep", "value": []string{}}}, "project": map[string]string{"id": "p1"}, "status": map[string]string{"id": status, "name": name}}}}
			case "get_issue_types":
				result = map[string]any{"structuredContent": map[string]any{"issueTypes": []any{map[string]string{"id": "type1", "name": "需求"}}, "pageInfo": map[string]bool{"hasNextPage": false}}}
			case "create_new_issue":
				result = map[string]any{"structuredContent": map[string]any{"result": "SUCCESS", "data": map[string]string{"id": "created"}}}
			case "get_issue_executable_workflows":
				result = map[string]any{"structuredContent": map[string]any{"result": "SUCCESS", "data": []any{map[string]string{"id": "flow", "start": "ready", "end": "active", "name": "研发中"}}}}
			case "get_issue_status":
				result = map[string]any{"structuredContent": map[string]any{"result": "SUCCESS", "data": []any{map[string]string{"id": "active", "name": "研发中"}}}}
			case "execute_issue_workflow":
				status = "active"
				result = map[string]any{"structuredContent": map[string]any{"result": "SUCCESS", "data": map[string]any{}}}
			default:
				t.Fatal(req.Params.Name)
			}
		default:
			t.Fatal(req.Method)
		}
		raw, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": result})
		return &http.Response{StatusCode: code, Header: make(http.Header), Body: io.NopCloser(bytes.NewReader(raw))}, nil
	})
	local, err := OpenTasks(fileRoot)
	if err != nil {
		t.Fatal(err)
	}
	online, err := OpenTasks(remote)
	if err != nil {
		t.Fatal(err)
	}
	keys := func(v any) []string {
		t.Helper()
		b, _ := json.Marshal(v)
		var m map[string]json.RawMessage
		if err := json.Unmarshal(b, &m); err != nil {
			t.Fatal(err)
		}
		out := []string{}
		for k := range m {
			out = append(out, k)
		}
		sort.Strings(out)
		return out
	}
	same := func(a, b any) {
		t.Helper()
		x, y := keys(a), keys(b)
		if len(x) != len(y) {
			t.Fatalf("keys %v != %v", x, y)
		}
		for i := range x {
			if x[i] != y[i] {
				t.Fatalf("keys %v != %v", x, y)
			}
		}
	}
	localService, err := Open(fileRoot)
	if err != nil {
		t.Fatal(err)
	}
	remoteService, err := Open(remote)
	if err != nil {
		t.Fatal(err)
	}
	projectA, err := localService.ProjectInfo(ctx)
	if err != nil {
		t.Fatal(err)
	}
	projectB, err := remoteService.ProjectInfo(ctx)
	if err != nil {
		t.Fatal(err)
	}
	same(projectA, projectB)
	iterationsA, err := localService.ListIterations(ctx)
	if err != nil {
		t.Fatal(err)
	}
	iterationsB, err := remoteService.ListIterations(ctx)
	if err != nil {
		t.Fatal(err)
	}
	same(iterationsA, iterationsB)
	same(iterationsA.Items[0], iterationsB.Items[0])
	lp, err := local.ListTasks(ctx, "core", "pending", 10, "")
	if err != nil {
		t.Fatal(err)
	}
	rp, err := online.ListTasks(ctx, "sprint1", "pending", 10, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(lp.Items) != 1 || len(rp.Items) != 1 {
		t.Fatalf("lists %+v %+v", lp, rp)
	}
	same(lp, rp)
	same(lp.Items[0], rp.Items[0])
	ld, err := local.GetTask(ctx, "A")
	if err != nil {
		t.Fatal(err)
	}
	rd, err := online.GetTask(ctx, "A")
	if err != nil {
		t.Fatal(err)
	}
	same(ld, rd)
	same(ld.Task, rd.Task)
	lctx, err := local.Context(ctx, "A", ContextOptions{MaxTokens: 100000})
	if err != nil {
		t.Fatal(err)
	}
	rctx, err := online.Context(ctx, "A", ContextOptions{MaxTokens: 100000})
	if err != nil {
		t.Fatal(err)
	}
	same(lctx, rctx)
	same(lctx.Task, rctx.Task)

	lc, err := local.CreateTask(ctx, CreateTaskOptions{Iteration: "core", Title: "New", Description: "body"})
	if err != nil {
		t.Fatal(err)
	}
	rc, err := online.CreateTask(ctx, CreateTaskOptions{Iteration: "sprint1", Title: "New", Description: "body"})
	if err != nil {
		t.Fatal(err)
	}
	same(lc, rc)
	lclaim, err := local.Claim(ctx, "A", ClaimOptions{Actor: "agent", Duration: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	rclaim, err := online.Claim(ctx, "A", ClaimOptions{})
	if err != nil {
		t.Fatal(err)
	}
	same(lclaim, rclaim)
}
