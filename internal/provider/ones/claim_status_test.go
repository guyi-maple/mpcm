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

func TestStatusClaimAndPlanningDoNotWriteDescription(t *testing.T) {
	root := t.TempDir()
	home := t.TempDir()
	t.Setenv("HOME", home)
	if err := os.MkdirAll(filepath.Join(home, ".mpcm", "provider"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".mpcm", "provider", "ones-mcp.token"), []byte("token"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ConfigFile), []byte("provider: ones.cn\nmcp: {url: 'https://mcp.ones.cn/mcp'}\nprojectID: p1\n"), 0600); err != nil {
		t.Fatal(err)
	}
	state := "pending"
	owner := "other"
	names := map[string]string{"pending": "待规划", "design": "方案设计中", "ready": "方案评审通过", "active": "开发中"}
	writes := 0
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
			var data any
			switch req.Params.Name {
			case "get_issue_details":
				data = map[string]any{"id": "A", "project": map[string]string{"id": "p1"}, "issueType": map[string]string{"name": "需求"}, "status": map[string]string{"id": state, "name": names[state]}, "description": "<p>保持富文本</p>", "assignee": map[string]string{"id": owner}}
			case "get_issue_status":
				data = []any{map[string]string{"id": "design", "name": names["design"]}, map[string]string{"id": "ready", "name": names["ready"]}, map[string]string{"id": "active", "name": names["active"]}}
			case "get_issue_executable_workflows":
				next := map[string]string{"pending": "design", "design": "ready", "ready": "active"}[state]
				data = []any{map[string]string{"id": "flow", "start": state, "end": next, "name": "任意流转名"}}
			case "who_am_i":
				data = map[string]string{"id": "user1"}
			case "update_issue":
				if _, ok := req.Params.Arguments["fieldValues"]; ok {
					t.Fatal("description fields modified")
				}
				owner = req.Params.Arguments["assignee"].(string)
				writes++
				data = map[string]any{}
			case "execute_issue_workflow":
				if _, ok := req.Params.Arguments["fieldValues"]; ok {
					t.Fatal("description fields modified")
				}
				state = map[string]string{"pending": "design", "design": "ready", "ready": "active"}[state]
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
		return &http.Response{StatusCode: code, Header: make(http.Header), Body: io.NopCloser(bytes.NewReader(b))}, nil
	})
	if err := AdvanceRequirement(context.Background(), root, "A"); err != nil || state != "ready" || writes != 2 {
		t.Fatalf("planning state=%s writes=%d error=%v", state, writes, err)
	}
	if err := AdvanceRequirement(context.Background(), root, "A"); err != nil || writes != 2 {
		t.Fatalf("planning repeat %v", err)
	}
	claimed, err := ClaimByStatus(context.Background(), root, "A", "", false)
	if err != nil || claimed.Status != "开发中" || writes != 3 {
		t.Fatalf("claim %+v %v", claimed, err)
	}
	if _, err = ClaimByStatus(context.Background(), root, "A", "", false); err == nil {
		t.Fatal("duplicate claim accepted")
	}
	forced, err := ClaimByStatus(context.Background(), root, "A", "", true)
	if err != nil || !forced.Forced || owner != "user1" || writes != 4 {
		t.Fatalf("force %+v owner=%s writes=%d err=%v", forced, owner, writes, err)
	}
}
