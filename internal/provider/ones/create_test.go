package ones

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"testing"
)

func TestCreateIssueSelectsTypeAndIteration(t *testing.T) {
	root := t.TempDir()
	home := t.TempDir()
	t.Setenv("HOME", home)
	if err := os.MkdirAll(filepath.Join(home, ".mpcm", "provider"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".mpcm", "provider", "ones-mcp.token"), []byte("token"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ConfigFile), []byte("provider: ones.cn\nmcp: {url: 'https://mcp.ones.cn/mcp'}\nprojectID: project1\n"), 0600); err != nil {
		t.Fatal(err)
	}
	old := http.DefaultTransport
	defer func() { http.DefaultTransport = old }()
	var got map[string]any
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
			switch req.Params.Name {
			case "get_issue_types":
				result = map[string]any{"structuredContent": map[string]any{"issueTypes": []any{map[string]any{"id": "req", "name": "需求"}, map[string]any{"id": "sub", "name": "子任务"}}, "pageInfo": map[string]any{"hasNextPage": false}}}
			case "create_new_issue":
				got = req.Params.Arguments
				result = map[string]any{"structuredContent": map[string]any{"result": "SUCCESS", "data": map[string]any{"id": "issue1"}}}
			default:
				t.Fatal(req.Params.Name)
			}
		default:
			t.Fatal(req.Method)
		}
		body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": result})
		return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(bytes.NewReader(body))}, nil
	})
	for _, tc := range []struct{ parent, want string }{{"", "req"}, {"parent1", "sub"}} {
		if _, err := CreateIssue(context.Background(), root, "sprint1", "title", "description", tc.parent); err != nil {
			t.Fatal(err)
		}
		if got["issueTypeID"] != tc.want || got["parentID"] != nil && got["parentID"] != tc.parent {
			t.Fatalf("unexpected args %+v", got)
		}
		fields := got["fieldValues"].([]any)
		if fields[0].(map[string]any)["value"] != "sprint1" {
			t.Fatalf("missing sprint: %+v", got)
		}
	}
}
