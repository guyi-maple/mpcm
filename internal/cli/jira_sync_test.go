package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"mpcm/internal/filestorage"
	"mpcm/internal/jiratask"
	"mpcm/internal/testprovider"
)

type jiraSyncClient struct{ fail bool }

func (f *jiraSyncClient) Call(_ context.Context, method, path string, _ any, out any) error {
	u, err := url.Parse(path)
	if err != nil {
		return err
	}
	if method == "GET" && u.Path == "/rest/api/3/issue/P-1" && u.Query().Get("fields") == "subtasks" {
		return json.Unmarshal([]byte(`{"key":"P-1","fields":{"subtasks":[{"key":"P-2"}]}}`), out)
	}
	if method != "GET" || u.Path != "/rest/software/1.0/sprint/42/issue" {
		return errors.New("unexpected Jira request: " + path)
	}
	var data string
	if u.Query().Get("nextPageToken") == "" {
		data = `{"issues":[{"key":"P-1","fields":{"issuetype":{"id":"10","name":"Story","subtask":false},"summary":"First","updated":"v1","status":{"id":"1","statusCategory":{"key":"new"}}}}],"isLast":false,"nextPageToken":"next"}`
	} else {
		if f.fail {
			return errors.New("second page failed")
		}
		data = `{"issues":[{"key":"P-2","fields":{"issuetype":{"id":"11","name":"Subtask","subtask":true},"summary":"Second","updated":"v2","parent":{"key":"P-1"},"status":{"id":"2","statusCategory":{"key":"indeterminate"}}}}],"isLast":true}`
	}
	return json.Unmarshal([]byte(data), out)
}
func TestJiraSprintSyncWorkflow(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("MPCM_CONFIG", filepath.Join(dir, "config.yaml"))
	svc, err := testprovider.New(filepath.Join(dir, "state"))
	if err != nil {
		t.Fatal(err)
	}
	client := &jiraSyncClient{fail: true}
	svc.Tasks = jiratask.Provider{Client: client, Project: "P"}
	svc.TaskNamespace = "jira:https://example.invalid:P"
	run := func(want int, args ...string) string {
		t.Helper()
		var out, errout bytes.Buffer
		code := ExecuteWithService(args, strings.NewReader(""), &out, &errout, svc)
		if code != want {
			t.Fatalf("%v: %d %s %s", args, code, out.String(), errout.String())
		}
		return out.String() + errout.String()
	}
	run(0, "iteration", "create", "i", "--name", "Iteration")
	run(0, "iteration", "current", "i")
	run(0, "iteration", "bind", "i", "--provider-iteration", "42")
	if got := run(1, "task", "sync"); !strings.Contains(got, "second page failed") {
		t.Fatal(got)
	}
	store := svc.Storage.(filestorage.Provider)
	ids, err := store.ListIterationTasks(context.Background(), "i", svc.TaskNamespace)
	if err != nil || len(ids) != 0 {
		t.Fatalf("partial sync %v %v", ids, err)
	}
	client.fail = false
	run(0, "task", "sync")
	run(0, "task", "sync")
	ids, err = store.ListIterationTasks(context.Background(), "i", svc.TaskNamespace)
	if err != nil || len(ids) != 2 {
		t.Fatalf("sync not idempotent: %v %v", ids, err)
	}
}
