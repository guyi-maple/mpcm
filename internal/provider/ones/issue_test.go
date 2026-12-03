package ones

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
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
	view, err := fetchIssue(context.Background(), cfg, c, "issue1")
	if err != nil || view.Issue.Title != "Task" || view.HasDesignRefs {
		t.Fatalf("%+v %v", view, err)
	}
	c.next = 0
	cfg.ProjectID = "p2"
	if _, err := fetchIssue(context.Background(), cfg, c, "issue1"); err == nil {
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
	dir := filepath.Join(root, ".project", "modules", "core")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".project", "project.yaml"), []byte("schemaVersion: 1\nid: demo\nname: Demo\nobjective: test\ntechnology: {}\nconstraints: []\nmodules:\n  - id: core\n    name: Core\n    dependencies: []\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "design.md"), []byte("## Shared\n<!-- pcm:section=shared -->\nbranch text\n"), 0600); err != nil {
		t.Fatal(err)
	}
	desc, err := PutDescriptionRefs("description", []DesignRef{{Module: "core", Section: "shared"}})
	if err != nil {
		t.Fatal(err)
	}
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

	claimed, err := ClaimTask(context.Background(), root, "A", "agent", "start", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if claimed.Version != 1 || statusA != "running" {
		t.Fatalf("claim %+v %s", claimed, statusA)
	}
	if _, err := ClaimTask(context.Background(), root, "A", "other", "start", time.Hour); err == nil {
		t.Fatal("duplicate claim accepted")
	}
	renewed, err := RenewTaskLease(context.Background(), root, "A", "agent", claimed.SessionID, 1, time.Hour)
	if err != nil || renewed.Version != 2 {
		t.Fatalf("renew %+v %v", renewed, err)
	}
	if _, err := TransitionTask(context.Background(), root, "A", "finish", "agent", "wrong", 2); err == nil {
		t.Fatal("wrong session accepted")
	}
	if _, err := TransitionTask(context.Background(), root, "A", "finish", "agent", claimed.SessionID, 1); err == nil {
		t.Fatal("stale lease version accepted")
	}
	designPath := filepath.Join(dir, "design.md")
	if err := os.WriteFile(designPath, []byte("## Shared\n<!-- pcm:section=shared -->\nchanged\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := TransitionTask(context.Background(), root, "A", "finish", "agent", claimed.SessionID, 2); err == nil || statusA != "running" {
		t.Fatal("changed context accepted")
	}
	if err := os.WriteFile(designPath, []byte("## Shared\n<!-- pcm:section=shared -->\nbranch text\n"), 0600); err != nil {
		t.Fatal(err)
	}
	changed, err := TransitionTask(context.Background(), root, "A", "finish", "agent", claimed.SessionID, 2)
	if err != nil || changed.Issue.Status.ID != "done" {
		t.Fatalf("transition %+v %v", changed, err)
	}
	_, finalBlock, _, err := parseDescriptionBlock(descA)
	if err != nil || finalBlock.Lease == nil || finalBlock.Lease.Version != 3 {
		t.Fatalf("final lease %+v %v", finalBlock.Lease, err)
	}
	expiration, err := time.Parse(time.RFC3339Nano, finalBlock.Lease.ExpiresAt)
	if err != nil || expiration.After(time.Now()) {
		t.Fatal("completed task retained active lease")
	}
}

func TestWriteRefsChecksHashAndVerifiesUpdate(t *testing.T) {
	root := t.TempDir()
	home := t.TempDir()
	t.Setenv("HOME", home)
	if err := os.MkdirAll(filepath.Join(home, ".mpcm", "provider"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".mpcm", "provider", "ones-mcp.token"), []byte("token"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ConfigFile), []byte("provider: ones.cn\nmcp: {url: 'https://mcp.ones.cn/mcp'}\nprojectID: p1\nfields: {description: field002}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	original := "body"
	description := original
	writes := 0
	old := http.DefaultTransport
	defer func() { http.DefaultTransport = old }()
	http.DefaultTransport = transportFunc(func(r *http.Request) (*http.Response, error) {
		var req struct {
			ID     int    `json:"id"`
			Method string `json:"method"`
			Params struct {
				Name      string          `json:"name"`
				Arguments json.RawMessage `json:"arguments"`
			} `json:"params"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Fatal(err)
		}
		var result any
		status := 200
		switch req.Method {
		case "initialize":
			result = map[string]any{"protocolVersion": "2025-03-26"}
		case "notifications/initialized":
			status = 202
		case "tools/list":
			result = map[string]any{"tools": []any{}}
		case "tools/call":
			if req.Params.Name == "get_issue_details" {
				result = map[string]any{"structuredContent": map[string]any{"result": "SUCCESS", "data": map[string]any{"id": "A", "project": map[string]string{"id": "p1"}, "descriptionText": description}}}
			} else if req.Params.Name == "update_issue" {
				var args struct {
					Values []struct {
						Value string `json:"value"`
					} `json:"fieldValues"`
				}
				if err := json.Unmarshal(req.Params.Arguments, &args); err != nil {
					t.Fatal(err)
				}
				description = args.Values[0].Value
				writes++
				result = map[string]any{"structuredContent": map[string]any{"result": "SUCCESS"}}
			} else {
				t.Fatal(req.Params.Name)
			}
		default:
			t.Fatal(req.Method)
		}
		b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": result})
		return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(bytes.NewReader(b))}, nil
	})
	if _, err := WriteRefs(context.Background(), root, "A", "sha256:wrong", nil); err == nil || writes != 0 {
		t.Fatal("stale hash accepted")
	}
	sum := sha256.Sum256([]byte(original))
	hash := "sha256:" + hex.EncodeToString(sum[:])
	got, err := WriteRefs(context.Background(), root, "A", hash, []DesignRef{{Module: "core", Section: "intro"}})
	if err != nil || writes != 1 || len(got.DesignRefs) != 1 {
		t.Fatalf("%+v %v", got, err)
	}
	description, err = PutDescriptionLease(description, &Lease{Version: 1, Owner: "agent", SessionID: "session", ExpiresAt: time.Now().Add(time.Hour).UTC().Format(time.RFC3339Nano), ContextHash: "sha256:example"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := RenewTaskLease(context.Background(), root, "A", "agent", "wrong", 1, time.Minute); err == nil || writes != 1 {
		t.Fatal("wrong session accepted")
	}
	lease, err := RenewTaskLease(context.Background(), root, "A", "agent", "session", 1, time.Minute)
	if err != nil || lease.Version != 2 || writes != 2 {
		t.Fatalf("renew: %+v %v", lease, err)
	}
	_, block, _, err := parseDescriptionBlock(description)
	if err != nil || block.Lease == nil || block.Lease.Version != 2 || len(block.DesignRefs) != 1 {
		t.Fatalf("description changed incorrectly: %+v %v", block, err)
	}
}
