package jiratask

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"mpcm/internal/core"
)

type fakeClient struct {
	handler func(string, string, any) (string, error)
	calls   []string
}

func (f *fakeClient) Call(_ context.Context, method, path string, body, out any) error {
	f.calls = append(f.calls, method+" "+path)
	result, err := f.handler(method, path, body)
	if err != nil {
		return err
	}
	if out != nil {
		return json.Unmarshal([]byte(result), out)
	}
	return nil
}
func issueJSON(status string) string {
	return fmt.Sprintf(`{"key":"P-1","fields":{"issuetype":{"id":"100","name":"Task","subtask":false},"summary":"hello","description":{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"body"}]}]},"updated":"v1","status":{"id":"1","statusCategory":{"key":%q}}}}`, status)
}
func TestGetAndConflict(t *testing.T) {
	f := &fakeClient{handler: func(_, _ string, _ any) (string, error) { return issueJSON("new"), nil }}
	p := Provider{Client: f}
	task, err := p.Get(context.Background(), "P-1")
	if err != nil || task.Status != "todo" || task.Description != "body" || task.Version != "v1" {
		t.Fatalf("task=%+v err=%v", task, err)
	}
	_, err = p.UpdateStatus(context.Background(), core.Transition{TaskID: "P-1", From: "todo", To: "doing", ExpectedVersion: "old"})
	if !errors.Is(err, core.ErrOperationNotApplied) {
		t.Fatalf("expected conflict: %v", err)
	}
}
func TestListPagination(t *testing.T) {
	n := 0
	f := &fakeClient{handler: func(_, _ string, body any) (string, error) {
		n++
		if n == 1 {
			return `{"issues":[],"nextPageToken":"next","isLast":false}`, nil
		}
		if body.(map[string]any)["nextPageToken"] != "next" {
			t.Fatal("missing cursor")
		}
		return `{"issues":[` + issueJSON("done") + `],"isLast":true}`, nil
	}}
	tasks, err := (Provider{Client: f, Project: "P"}).List(context.Background())
	if err != nil || len(tasks) != 1 || tasks[0].Status != "done" {
		t.Fatalf("%+v %v", tasks, err)
	}
}
func TestTransitionAmbiguityDoesNotWrite(t *testing.T) {
	f := &fakeClient{handler: func(method, path string, _ any) (string, error) {
		if strings.HasSuffix(path, "/transitions") {
			return `{"transitions":[{"id":"1","to":{"statusCategory":{"key":"indeterminate"}}},{"id":"2","to":{"statusCategory":{"key":"indeterminate"}}}]}`, nil
		}
		return issueJSON("new"), nil
	}}
	_, err := (Provider{Client: f}).UpdateStatus(context.Background(), core.Transition{TaskID: "P-1", From: "todo", To: "doing", ExpectedVersion: "v1"})
	if !errors.Is(err, core.ErrOperationNotApplied) {
		t.Fatal(err)
	}
	for _, call := range f.calls {
		if strings.HasPrefix(call, "POST") {
			t.Fatal(call)
		}
	}
}

func TestTransitionSuccess(t *testing.T) {
	changed := false
	f := &fakeClient{handler: func(method, path string, body any) (string, error) {
		if strings.HasSuffix(path, "/transitions") {
			if method == "POST" {
				changed = true
				return "", nil
			}
			return `{"transitions":[{"id":"21","to":{"statusCategory":{"key":"indeterminate"}}}]}`, nil
		}
		if changed {
			return issueJSON("indeterminate"), nil
		}
		return issueJSON("new"), nil
	}}
	task, err := (Provider{Client: f}).UpdateStatus(context.Background(), core.Transition{TaskID: "P-1", From: "todo", To: "doing", ExpectedVersion: "v1"})
	if err != nil || task.Status != "doing" || !changed {
		t.Fatalf("%+v %v", task, err)
	}
}

func TestCreateSendsCloudADFAndSubtaskType(t *testing.T) {
	f := &fakeClient{handler: func(method, path string, body any) (string, error) {
		if method == "POST" {
			fields := body.(map[string]any)["fields"].(map[string]any)
			if fields["parent"].(map[string]string)["key"] != "P-2" || fields["issuetype"].(map[string]string)["id"] != "sub" {
				t.Fatal(fields)
			}
			if fields["description"].(map[string]any)["type"] != "doc" {
				t.Fatal(fields)
			}
			return `{"key":"P-1"}`, nil
		}
		return issueJSON("new"), nil
	}}
	task, err := (Provider{Client: f, Project: "P", IssueType: "task", SubtaskType: "sub"}).Create(context.Background(), core.Task{Title: "hello", Description: "body", ParentID: "P-2"})
	if err != nil || task.ID != "P-1" {
		t.Fatalf("%+v %v", task, err)
	}
}

func TestConfiguredStatusDisambiguatesTransition(t *testing.T) {
	var selected string
	changed := false
	f := &fakeClient{handler: func(method, path string, body any) (string, error) {
		if strings.HasSuffix(path, "/transitions") {
			if method == "POST" {
				selected = body.(map[string]any)["transition"].(map[string]string)["id"]
				changed = true
				return "", nil
			}
			return `{"transitions":[{"id":"21","to":{"id":"3","statusCategory":{"key":"indeterminate"}}},{"id":"31","to":{"id":"4","statusCategory":{"key":"indeterminate"}}}]}`, nil
		}
		if changed {
			return issueJSON("indeterminate"), nil
		}
		return issueJSON("new"), nil
	}}
	p := Provider{Client: f, StatusTargets: map[string]string{"doing": "3"}}
	_, err := p.UpdateStatus(context.Background(), core.Transition{TaskID: "P-1", From: "todo", To: "doing", ExpectedVersion: "v1"})
	if err != nil || selected != "21" {
		t.Fatalf("selected=%q err=%v", selected, err)
	}
}
func TestHierarchyLimits(t *testing.T) {
	for _, tc := range []struct {
		p     Provider
		depth int
	}{{Provider{}, 1}, {Provider{SubtaskType: "123"}, 2}} {
		h := tc.p.Hierarchy()
		if !h.Known || h.MaxDepth != tc.depth {
			t.Fatal(h)
		}
	}
}
