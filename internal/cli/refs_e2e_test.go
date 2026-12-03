package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mpcm/internal/application"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type refsTransport func(*http.Request) (*http.Response, error)

func (f refsTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// 模拟 ONES MCP，覆盖 CLI、章节校验、写入及读取复核。
func TestRefsSetStoresLocally(t *testing.T) {
	root := t.TempDir()
	ctx := context.Background()
	project := []byte("schemaVersion: 1\nid: demo\nname: Demo\nobjective: test\ntechnology: {}\nconstraints: []\niterations:\n  - id: core\n    name: Core\n    dependencies: []\n")
	if _, err := application.Init(ctx, root, project); err != nil {
		t.Fatal(err)
	}
	design := []byte("## Intro\n<!-- pcm:section=intro -->\nContent\n")
	tasks := []byte("schemaVersion: 1\niterationId: core\ntasks:\n  - id: A\n    title: Test\n    description: body\n    designRefs: []\n    acceptanceCriteria: []\n")
	if err := application.ImportModule(ctx, root, "core", design, tasks); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, ".mpcm-local"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".mpcm-local", "provider"), []byte("ones.cn"), 0600); err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	if err := os.MkdirAll(filepath.Join(home, ".mpcm", "provider"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".mpcm", "provider", "ones-mcp.token"), []byte("token"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".mpcm-provider.yaml"), []byte("provider: ones.cn\nmcp: {url: 'https://mcp.ones.cn/mcp'}\nprojectID: p1\n"), 0600); err != nil {
		t.Fatal(err)
	}
	previous := http.DefaultTransport
	defer func() { http.DefaultTransport = previous }()
	http.DefaultTransport = refsTransport(func(r *http.Request) (*http.Response, error) {
		var req struct {
			ID     int    `json:"id"`
			Method string `json:"method"`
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
			result = map[string]any{"structuredContent": map[string]any{"result": "SUCCESS", "data": map[string]any{"id": "A", "project": map[string]string{"id": "p1"}, "issueType": map[string]string{"name": "子任务"}}}}
		default:
			t.Fatal(req.Method)
		}
		b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": result})
		return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(bytes.NewReader(b))}, nil
	})
	refs := filepath.Join(root, "refs.json")
	if err := os.WriteFile(refs, []byte(`[{"iteration":"core","section":"intro"}]`), 0600); err != nil {
		t.Fatal(err)
	}
	var out, diag bytes.Buffer
	code := ExecuteWithInput([]string{"--root", root, "task", "refs-set", "A", "--file", refs}, strings.NewReader(""), &out, &diag)
	if code != 0 {
		t.Fatalf("code %d output %s diag %s", code, out.String(), diag.String())
	}
	got, err := application.GetTask(ctx, root, "A")
	if err != nil || len(got.Task.DesignRefs) != 1 || got.Task.DesignRefs[0].Section != "intro" {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestONESCurrentIterationUsedByTaskList(t *testing.T) {
	root := t.TempDir()
	home := t.TempDir()
	t.Setenv("HOME", home)
	for _, dir := range []string{filepath.Join(root, ".mpcm-local"), filepath.Join(home, ".mpcm", "provider")} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	files := map[string]string{filepath.Join(root, ".mpcm-local", "provider"): "ones.cn", filepath.Join(root, ".mpcm-provider.yaml"): "provider: ones.cn\nmcp: {url: 'https://mcp.ones.cn/mcp'}\nprojectID: p1\n", filepath.Join(home, ".mpcm", "provider", "ones-mcp.token"): "token", filepath.Join(root, ".mpcm-local", "current-iteration.json"): `{"provider":"ones.cn","projectId":"p1","id":"sprint1"}`}
	for path, data := range files {
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	previous := http.DefaultTransport
	defer func() { http.DefaultTransport = previous }()
	query := ""
	http.DefaultTransport = refsTransport(func(r *http.Request) (*http.Response, error) {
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
			if req.Params.Name == "get_onesql_grammar_help" {
				result = map[string]any{}
			} else if req.Params.Name == "query_issues_by_onesql" {
				query = req.Params.Arguments["query"].(string)
				result = map[string]any{"structuredContent": map[string]any{"data": []any{}, "page_info": map[string]any{"has_next_page": false}}}
			} else {
				t.Fatal(req.Params.Name)
			}
		default:
			t.Fatal(req.Method)
		}
		b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": result})
		return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(bytes.NewReader(b))}, nil
	})
	var out, diag bytes.Buffer
	code := ExecuteWithInput([]string{"--root", root, "task", "list", "--format", "json"}, strings.NewReader(""), &out, &diag)
	if code != 0 || !strings.Contains(query, "field011 = 'sprint1'") {
		t.Fatalf("code=%d query=%s diag=%s", code, query, diag.String())
	}
}
