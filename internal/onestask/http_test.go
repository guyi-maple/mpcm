package onestask

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestHTTPClientSessionAndToolMapping(t *testing.T) {
	tokenPath := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(tokenPath, []byte("test-token"), 0600); err != nil {
		t.Fatal(err)
	}
	calls := []string{}
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-token" {
			t.Error("missing authorization")
			http.Error(w, "unauthorized", 401)
			return
		}
		var req struct {
			Method string `json:"method"`
			Params struct {
				Name string `json:"name"`
			} `json:"params"`
			ID any `json:"id"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
			return
		}
		calls = append(calls, req.Method)
		if req.Method == "initialize" {
			w.Header().Set("Mcp-Session-Id", "session")
			json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": map[string]any{"protocolVersion": "2025-03-26"}})
			return
		}
		if r.Header.Get("Mcp-Session-Id") != "session" {
			t.Error("missing session")
		}
		if req.Method == "notifications/initialized" {
			w.WriteHeader(202)
			return
		}
		if req.Params.Name != "get_issue_details" {
			t.Error(req.Params.Name)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		w.Write([]byte("event: message\ndata: {\"jsonrpc\":\"2.0\",\"id\":2,\"result\":{\"structuredContent\":{\"result\":\"SUCCESS\",\"data\":{\"id\":\"x\",\"title\":\"hello\",\"status\":{\"id\":\"todo\"},\"serverUpdateStamp\":1796289258413000}}}}\n\n"))
	})
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, r)
		return rec.Result(), nil
	})}
	p := Provider{Client: HTTPClient{URL: "https://example.invalid/mcp", TokenFile: tokenPath, HTTP: client}, StatusMap: map[string]string{"todo": "todo"}}
	task, err := p.Get(context.Background(), "x")
	if err != nil {
		t.Fatal(err)
	}
	if task.Title != "hello" || task.Version != "1796289258413000" || task.Status != "todo" {
		t.Fatalf("%+v", task)
	}
	if len(calls) != 3 {
		t.Fatalf("calls: %v", calls)
	}
}
