package jiratask

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"mpcm/internal/output"
)

func TestStatusListTextAndJSON(t *testing.T) {
	fake := &fakeClient{handler: func(method, path string, _ any) (string, error) {
		if method != "GET" || path != "/rest/api/3/project/ABC/statuses" {
			t.Fatalf("unexpected request %s %s", method, path)
		}
		return `[{"id":"1","name":"Task","statuses":[{"id":"3","name":"In Progress","statusCategory":{"key":"indeterminate"}},{"id":"4","name":"Review","statusCategory":{"key":"indeterminate"}}]},{"id":"2","name":"Subtask","statuses":[{"id":"3","name":"In Progress","statusCategory":{"key":"indeterminate"}}]}]`, nil
	}}
	for _, jsonMode := range []bool{false, true} {
		var out bytes.Buffer
		err := statusCommand(output.WithJSON(context.Background(), jsonMode), []string{"list", "--issue-type", "1"}, map[string]string{"project": "ABC"}, fake, &out)
		if err != nil || !strings.Contains(out.String(), "Review") || strings.Contains(out.String(), "Subtask") {
			t.Fatalf("%q %v", out.String(), err)
		}
		if jsonMode {
			var rows []projectStatus
			if err = json.Unmarshal(out.Bytes(), &rows); err != nil || len(rows) != 2 || rows[0].State != "doing" {
				t.Fatalf("%s %v", out.String(), err)
			}
		} else if !strings.Contains(out.String(), "STATUS_ID") {
			t.Fatal(out.String())
		}
	}
}
func TestStatusListErrors(t *testing.T) {
	var out bytes.Buffer
	fake := &fakeClient{handler: func(_, _ string, _ any) (string, error) { return `[]`, nil }}
	if err := statusCommand(context.Background(), []string{"list", "--issue-type", "missing"}, map[string]string{"project": "P"}, fake, &out); err == nil {
		t.Fatal("missing type accepted")
	}
	fake.handler = func(_, _ string, _ any) (string, error) { return "", errors.New("denied") }
	if err := statusCommand(context.Background(), []string{"list"}, map[string]string{"project": "P"}, fake, &out); err == nil {
		t.Fatal("API error ignored")
	}
}
