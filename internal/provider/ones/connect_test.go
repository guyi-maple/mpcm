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

func TestConnectAcceptsDiscoveredToolNames(t *testing.T) {
	root := t.TempDir()
	home := t.TempDir()
	t.Setenv("HOME", home)
	old := http.DefaultTransport
	defer func() { http.DefaultTransport = old }()
	http.DefaultTransport = transportFunc(func(r *http.Request) (*http.Response, error) {
		var req struct {
			Method string `json:"method"`
			ID     int    `json:"id"`
			Params struct {
				Name string `json:"name"`
			} `json:"params"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Fatal(err)
		}
		status := 200
		body := ""
		switch req.Method {
		case "initialize":
			body = `{"jsonrpc":"2.0","id":1,"result":{"protocolVersion":"2025-03-26"}}`
		case "notifications/initialized":
			status = 202
		case "tools/list":
			body = `{"jsonrpc":"2.0","id":3,"result":{"tools":[{"name":"search_for_projects"},{"name":"get_issue_fields"}]}}`
		case "tools/call":
			data := `{"data":{"list":[{"id":"p1","name":"Project"}]},"result":"SUCCESS"}`
			if req.Params.Name == "get_issue_fields" {
				data = `{"data":{"list":[{"uuid":"field054","name":"所属模块","field_type_uuid":"multi_project_module","value_type_desc":"multi_reference_object"}],"pageInfo":{"hasNextPage":false}},"result":"SUCCESS"}`
			}
			body = fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"result":{"structuredContent":%s}}`, req.ID, data)
		default:
			t.Fatalf("unexpected %s", req.Method)
		}
		return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	var output bytes.Buffer
	if err := Connect(context.Background(), root, strings.NewReader("secret\n\n1\n"), &output, true); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(output.String(), "Project") || strings.Contains(output.String(), "secret") {
		t.Fatalf("unexpected output %s", output.String())
	}
	if _, err := os.Stat(filepath.Join(home, ".mpcm", "provider", "ones-mcp.token")); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(root)
	if err != nil || cfg.ProjectID != "p1" || cfg.Fields.Module != "field054" {
		t.Fatalf("project and field mapping: %+v %v", cfg, err)
	}
	before, err := os.ReadFile(filepath.Join(root, ConfigFile))
	if err != nil {
		t.Fatal(err)
	}
	if err := Connect(context.Background(), root, strings.NewReader("\n99\n"), &bytes.Buffer{}, true); err == nil {
		t.Fatal("invalid project selection accepted")
	}
	after, err := os.ReadFile(filepath.Join(root, ConfigFile))
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("failed setup changed existing config")
	}
}

func TestSelectProjectValidatesAndWritesConfig(t *testing.T) {
	root := t.TempDir()
	home := t.TempDir()
	t.Setenv("HOME", home)
	if err := os.MkdirAll(filepath.Join(home, ".mpcm", "provider"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".mpcm", "provider", "ones-mcp.token"), []byte("token"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ConfigFile), []byte("provider: ones.cn\nmcp:\n  url: https://mcp.ones.cn/mcp\n"), 0600); err != nil {
		t.Fatal(err)
	}
	old := http.DefaultTransport
	defer func() { http.DefaultTransport = old }()
	http.DefaultTransport = transportFunc(func(r *http.Request) (*http.Response, error) {
		var req struct {
			Method string `json:"method"`
			ID     int    `json:"id"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Fatal(err)
		}
		body := ""
		status := 200
		switch req.Method {
		case "initialize":
			body = `{"jsonrpc":"2.0","id":1,"result":{"protocolVersion":"2025-03-26"}}`
		case "notifications/initialized":
			status = 202
		case "tools/list":
			body = `{"jsonrpc":"2.0","id":3,"result":{"tools":[{"name":"get_project_details_by_project_id"}]}}`
		case "tools/call":
			body = `{"jsonrpc":"2.0","id":4,"result":{"structuredContent":{"result":"SUCCESS","data":{"id":"p1"}}}}`
		default:
			t.Fatalf("unexpected %s", req.Method)
		}
		return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	if err := SelectProject(context.Background(), root, "p1"); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(root)
	if err != nil || cfg.ProjectID != "p1" {
		t.Fatalf("%+v %v", cfg, err)
	}
	if err := SelectProject(context.Background(), root, "p2"); err == nil {
		t.Fatal("mismatched project accepted")
	}
	cfg, err = Load(root)
	if err != nil || cfg.ProjectID != "p1" {
		t.Fatal("failed selection changed config")
	}
}
