package ones

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

type transportFunc func(*http.Request) (*http.Response, error)

func (f transportFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestMCPInitializeAndTools(t *testing.T) {
	var methods []string
	client := &http.Client{Transport: transportFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.String() != "https://mcp.ones.cn/mcp" || r.Header.Get("Authorization") != "Bearer secret" {
			t.Error("incorrect MCP request")
		}
		var req struct {
			Method string `json:"method"`
			ID     int    `json:"id"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Fatal(err)
		}
		methods = append(methods, req.Method)
		body := ""
		status := 200
		switch req.Method {
		case "initialize":
			body = `{"jsonrpc":"2.0","id":1,"result":{"protocolVersion":"2025-03-26","capabilities":{}}}`
		case "notifications/initialized":
			status = 202
		case "tools/list":
			if r.Header.Get("Mcp-Session-Id") != "session" {
				t.Error("session missing")
			}
			body = `{"jsonrpc":"2.0","id":3,"result":{"tools":[{"name":"get_project_list","inputSchema":{"type":"object"}}]}}`
		default:
			t.Errorf("unexpected %s", req.Method)
		}
		return &http.Response{StatusCode: status, Header: http.Header{"Mcp-Session-Id": []string{"session"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	c, err := NewMCPClient("https://mcp.ones.cn/mcp", "secret", client)
	if err != nil {
		t.Fatal(err)
	}
	tools, err := c.Initialize(context.Background())
	if err != nil || len(tools) != 1 || tools[0].Name != "get_project_list" {
		t.Fatalf("%+v %v", tools, err)
	}
	if strings.Join(methods, ",") != "initialize,notifications/initialized,tools/list" {
		t.Fatal(methods)
	}
}

func TestMCPUnauthorizedExplainsCredentials(t *testing.T) {
	client := &http.Client{Transport: transportFunc(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 401, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{"error":"invalid_token"}`))}, nil
	})}
	c, err := NewMCPClient("https://mcp.ones.cn/mcp", "secret", client)
	if err != nil {
		t.Fatal(err)
	}
	_, err = c.Initialize(context.Background())
	if err == nil || !strings.Contains(err.Error(), "MCP 手工 token") || strings.Contains(err.Error(), "secret") {
		t.Fatalf("unexpected error %v", err)
	}
}

func TestCallToolReportsError(t *testing.T) {
	client := &http.Client{Transport: transportFunc(func(r *http.Request) (*http.Response, error) {
		var request struct {
			Method string `json:"method"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Fatal(err)
		}
		if request.Method != "tools/call" {
			t.Fatalf("unexpected method %s", request.Method)
		}
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{"jsonrpc":"2.0","id":1,"result":{"isError":true,"content":[{"type":"text","text":"failure"}]}}`))}, nil
	})}
	c, err := NewMCPClient("https://mcp.ones.cn/mcp", "secret", client)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = c.CallTool(context.Background(), "search_for_projects", map[string]any{}); err == nil {
		t.Fatal("tool error ignored")
	}
}
