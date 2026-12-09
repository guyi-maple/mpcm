package jiratask

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"testing"

	"mpcm/internal/core"
)

func TestSprintListPaginationAndFilter(t *testing.T) {
	n := 0
	f := &fakeClient{handler: func(method, path string, _ any) (string, error) {
		if strings.Contains(path, "?fields=subtasks") {
			return `{"key":"P-1","fields":{"subtasks":[]}}`, nil
		}
		n++
		u, e := url.Parse(path)
		if e != nil || method != "GET" || u.Path != "/rest/software/1.0/sprint/123/issue" || u.Query().Get("jql") != `project = "P"` {
			t.Fatalf("unexpected %s %s", method, path)
		}
		if n == 1 {
			return `{"issues":[` + issueJSON("new") + `],"isLast":false,"nextPageToken":"next"}`, nil
		}
		if u.Query().Get("nextPageToken") != "next" {
			t.Fatal("missing token")
		}
		return `{"issues":[],"isLast":true}`, nil
	}}
	tasks, err := (Provider{Client: f, Project: "P"}).ListInIteration(context.Background(), core.ProviderIteration{ID: "123"})
	if err != nil || len(tasks) != 1 {
		t.Fatalf("%+v %v", tasks, err)
	}
}
func TestSprintCreateAndRecovery(t *testing.T) {
	f := &fakeClient{handler: func(method, path string, body any) (string, error) {
		switch {
		case method == "GET" && path == "/rest/agile/1.0/sprint/123":
			return `{"state":"active"}`, nil
		case method == "POST" && path == "/rest/api/3/issue":
			return `{"key":"P-1"}`, nil
		case method == "POST" && strings.HasSuffix(path, "/123/issue"):
			return "", errors.New("unavailable")
		default:
			return issueJSON("new"), nil
		}
	}}
	_, err := (Provider{Client: f, Project: "P", IssueType: "1"}).CreateInIteration(context.Background(), core.Task{Title: "x"}, core.ProviderIteration{ID: "123"})
	if err == nil || !strings.Contains(err.Error(), "P-1") || errors.Is(err, core.ErrOperationNotApplied) {
		t.Fatal(err)
	}
}
func TestSprintSubtaskInheritsAndValidatesParent(t *testing.T) {
	f := &fakeClient{handler: func(method, path string, body any) (string, error) {
		if strings.Contains(path, "/rest/software/") {
			return `{"issues":[` + issueJSON("new") + `],"isLast":true}`, nil
		}
		if strings.Contains(path, "?fields=subtasks") {
			return `{"key":"P-1","fields":{"subtasks":[]}}`, nil
		}
		if method == "POST" && path == "/rest/api/3/issue" {
			return `{"key":"P-2"}`, nil
		}
		child := strings.Replace(strings.Replace(issueJSON("new"), "P-1", "P-2", 1), `"summary":"hello"`, `"parent":{"key":"P-1"},"summary":"hello"`, 1)
		return strings.Replace(child, `"subtask":false`, `"subtask":true`, 1), nil
	}}
	p := Provider{Client: f, Project: "P", SubtaskType: "2"}
	task, err := p.CreateInIteration(context.Background(), core.Task{Title: "child", ParentID: "P-1"}, core.ProviderIteration{ID: "123"})
	if err != nil || task.ID == "" {
		t.Fatalf("%+v %v", task, err)
	}
	for _, call := range f.calls {
		if strings.Contains(call, "/rest/agile/1.0/sprint/") {
			t.Fatal(call)
		}
	}
	_, err = p.CreateInIteration(context.Background(), core.Task{Title: "child", ParentID: "P-9"}, core.ProviderIteration{ID: "123"})
	if !errors.Is(err, core.ErrOperationNotApplied) {
		t.Fatal(err)
	}
}
func TestSprintInvalidID(t *testing.T) {
	_, err := (Provider{}).ListInIteration(context.Background(), core.ProviderIteration{ID: "1/issue"})
	if err == nil {
		t.Fatal("expected error")
	}
}

func TestSprintListRejectsIncompleteOrDuplicatePages(t *testing.T) {
	for _, tc := range []struct {
		name    string
		replies []string
	}{
		{"missing issues", []string{`{"isLast":true}`}},
		{"missing cursor", []string{`{"issues":[],"isLast":false}`}},
		{"duplicate issue", []string{`{"issues":[` + issueJSON("new") + `],"isLast":false,"nextPageToken":"next"}`, `{"issues":[` + issueJSON("new") + `],"isLast":true}`}},
		{"repeated cursor", []string{`{"issues":[],"isLast":false,"nextPageToken":"next"}`, `{"issues":[],"isLast":false,"nextPageToken":"next"}`}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			n := 0
			f := &fakeClient{handler: func(_, _ string, _ any) (string, error) {
				if n >= len(tc.replies) {
					t.Fatal("unexpected extra request")
				}
				v := tc.replies[n]
				n++
				return v, nil
			}}
			tasks, err := (Provider{Client: f, Project: "P"}).ListInIteration(context.Background(), core.ProviderIteration{ID: "123"})
			if err == nil || tasks != nil {
				t.Fatalf("incomplete results returned: %+v %v", tasks, err)
			}
		})
	}
}
