package jiratask

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"strings"
	"testing"

	"mpcm/internal/output"
)

func TestDiscoverProjectsPaginationAndOutput(t *testing.T) {
	for _, jsonMode := range []bool{false, true} {
		t.Run(map[bool]string{false: "text", true: "json"}[jsonMode], func(t *testing.T) {
			n := 0
			f := &fakeClient{handler: func(method, path string, _ any) (string, error) {
				n++
				u, _ := url.Parse(path)
				if method != "GET" || u.Query().Get("query") != "Demo" {
					t.Fatal(path)
				}
				if n == 1 {
					return `{"startAt":0,"isLast":false,"values":[{"id":"1","key":"A","name":"Demo"}]}`, nil
				}
				if u.Query().Get("startAt") != "1" {
					t.Fatal(path)
				}
				return `{"startAt":1,"isLast":true,"values":[{"id":"2","key":"B","name":"Demo B"}]}`, nil
			}}
			var out bytes.Buffer
			err := discover(output.WithJSON(context.Background(), jsonMode), "project", "", "Demo", f, &out)
			if err != nil || !strings.Contains(out.String(), "Demo B") {
				t.Fatalf("%s %v", out.String(), err)
			}
			if jsonMode && !json.Valid(out.Bytes()) {
				t.Fatal(out.String())
			}
		})
	}
}
func TestDiscoverIssueTypes(t *testing.T) {
	f := &fakeClient{handler: func(method, path string, _ any) (string, error) {
		if path != "/rest/api/3/project/ABC" {
			t.Fatal(path)
		}
		return `{"issueTypes":[{"id":"100","name":"Task","subtask":false},{"id":"101","name":"Sub-task","subtask":true}]}`, nil
	}}
	for _, jsonMode := range []bool{false, true} {
		var out bytes.Buffer
		if err := discover(output.WithJSON(context.Background(), jsonMode), "issue-type", "ABC", "", f, &out); err != nil || !strings.Contains(out.String(), "101") || !strings.Contains(out.String(), "true") {
			t.Fatalf("%s %v", out.String(), err)
		}
		if jsonMode && !json.Valid(out.Bytes()) {
			t.Fatal(out.String())
		}
	}
}
func TestDiscoveryRejectsInvalidInputsAndPagination(t *testing.T) {
	var out bytes.Buffer
	if err := Discovery(context.Background(), []string{"project", "list"}, &out); err == nil {
		t.Fatal("expected required flags error")
	}
	f := &fakeClient{handler: func(_, _ string, _ any) (string, error) { return `{"startAt":0,"isLast":false,"values":[]}`, nil }}
	if err := discover(context.Background(), "project", "", "", f, &out); err == nil {
		t.Fatal("expected pagination error")
	}
	f.handler = func(_, _ string, _ any) (string, error) { return "", errors.New("denied") }
	if err := discover(context.Background(), "issue-type", "P", "", f, &out); err == nil {
		t.Fatal("expected API error")
	}
}
