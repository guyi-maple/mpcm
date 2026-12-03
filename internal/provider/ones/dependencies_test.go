package ones

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestQueryDependenciesRequiresExplicitField(t *testing.T) {
	for _, tc := range []struct {
		name, value string
		want        int
		valid       bool
	}{{"empty", "null", 0, true}, {"linked", `["other"]`, 1, true}, {"missing", "", 0, false}, {"bad", `[{}]`, 0, false}} {
		t.Run(tc.name, func(t *testing.T) {
			client := &http.Client{Transport: transportFunc(func(r *http.Request) (*http.Response, error) {
				var req struct {
					ID     int `json:"id"`
					Params struct {
						Name string `json:"name"`
					} `json:"params"`
				}
				if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
					t.Fatal(err)
				}
				result := `{}`
				if req.Params.Name == "query_issues_by_onesql" {
					field := ""
					if tc.value != "" {
						field = `,"dep":` + tc.value
					}
					result = `{"structuredContent":{"data":[{"type":"item","item":{"uuid":"A","field001":"A"` + field + `}}],"page_info":{"has_next_page":false}}}`
				}
				body := fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"result":%s}`, req.ID, result)
				return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}, nil
			})}
			c, err := NewMCPClient("https://mcp.ones.cn/mcp", "token", client)
			if err != nil {
				t.Fatal(err)
			}
			cfg := Config{ProjectID: "p1", Fields: FieldMapping{Dependencies: "dep"}}
			ids, err := queryDependencies(context.Background(), c, cfg, Issue{ID: "A", HumanReadableKey: "MPCM-1"})
			if (err == nil) != tc.valid || (tc.valid && len(ids) != tc.want) {
				t.Fatalf("ids=%v err=%v", ids, err)
			}
		})
	}
}

func TestAddIssueDependencyPreservesOtherFieldsAndRejectsCycle(t *testing.T) {
	root := t.TempDir()
	home := t.TempDir()
	t.Setenv("HOME", home)
	if err := os.MkdirAll(filepath.Join(home, ".mpcm", "provider"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".mpcm", "provider", "ones-mcp.token"), []byte("token"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ConfigFile), []byte("provider: ones.cn\nmcp: {url: 'https://mcp.ones.cn/mcp'}\nprojectID: p1\nfields: {dependencies: dep}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	values := map[string][]string{"A": {}, "B": {}}
	writes := 0
	previous := http.DefaultTransport
	defer func() { http.DefaultTransport = previous }()
	http.DefaultTransport = transportFunc(func(r *http.Request) (*http.Response, error) {
		var req struct {
			ID     int    `json:"id"`
			Method string `json:"method"`
			Params struct {
				Name      string                     `json:"name"`
				Arguments map[string]json.RawMessage `json:"arguments"`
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
				var id string
				_ = json.Unmarshal(req.Params.Arguments["issueID"], &id)
				data = map[string]any{"id": id, "project": map[string]string{"id": "p1"}, "fieldValues": []any{map[string]any{"fieldID": "dep", "value": values[id]}, map[string]any{"fieldID": "generic", "value": []string{"untouched"}}}}
			case "update_issue":
				var id string
				_ = json.Unmarshal(req.Params.Arguments["issueID"], &id)
				var fields []struct {
					ID    string   `json:"fieldID"`
					Value []string `json:"value"`
				}
				if err := json.Unmarshal(req.Params.Arguments["fieldValues"], &fields); err != nil {
					t.Fatal(err)
				}
				if len(fields) != 1 || fields[0].ID != "dep" {
					t.Fatalf("unexpected fields %+v", fields)
				}
				values[id] = fields[0].Value
				writes++
				data = map[string]any{}
			default:
				t.Fatal(req.Params.Name)
			}
			result = map[string]any{"structuredContent": map[string]any{"result": "SUCCESS", "data": data}}
		default:
			t.Fatal(req.Method)
		}
		b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": result})
		return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(bytes.NewReader(b))}, nil
	})
	ids, err := AddIssueDependency(context.Background(), root, "A", "B")
	if err != nil || len(ids) != 1 || ids[0] != "B" || writes != 1 {
		t.Fatalf("%v %v writes=%d", ids, err, writes)
	}
	if _, err = AddIssueDependency(context.Background(), root, "A", "B"); err != nil || writes != 1 {
		t.Fatalf("repeat %v writes=%d", err, writes)
	}
	if _, err = AddIssueDependency(context.Background(), root, "B", "A"); err == nil || writes != 1 {
		t.Fatalf("cycle accepted: %v", err)
	}
}
