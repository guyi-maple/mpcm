package onestask

import (
	"context"
	"encoding/json"
	"errors"
	"mpcm/internal/core"
	"strings"
	"testing"
)

type fakeClient struct {
	calls   []string
	version string
	status  string
	mutate  bool
}

func (f *fakeClient) Call(_ context.Context, name string, _ any, out any) error {
	f.calls = append(f.calls, name)
	var data any
	switch name {
	case "get_issue_details":
		data = map[string]any{"result": "SUCCESS", "data": map[string]any{"id": "id", "title": "task", "status": map[string]string{"id": f.status, "name": f.status}, "serverUpdateStamp": json.Number(f.version)}}
	case "get_issue_executable_workflows":
		data = map[string]any{"result": "SUCCESS", "data": []map[string]string{{"id": "workflow", "start": "todo", "end": "doing"}}}
		if f.mutate {
			f.version = "2"
		}
	case "execute_issue_workflow":
		f.status = "doing"
		f.version = "3"
		data = map[string]string{"result": "SUCCESS"}
	default:
		return errors.New("unexpected tool")
	}
	b, err := json.Marshal(data)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, out)
}
func TestTransitionChecksVersionAgainBeforeWrite(t *testing.T) {
	f := &fakeClient{version: "1", status: "todo", mutate: true}
	p := Provider{Client: f, StatusMap: map[string]string{"todo": "todo", "doing": "doing", "已关闭": "done"}}
	_, err := p.UpdateStatus(context.Background(), core.Transition{TaskID: "id", ExpectedVersion: "1", From: "todo", To: "doing"})
	if err == nil {
		t.Fatal("stale version accepted")
	}
	for _, c := range f.calls {
		if c == "execute_issue_workflow" {
			t.Fatal("stale transition was executed")
		}
	}
}
func TestTransitionSelectsWorkflow(t *testing.T) {
	f := &fakeClient{version: "1", status: "todo"}
	p := Provider{Client: f, StatusMap: map[string]string{"todo": "todo", "doing": "doing", "已关闭": "done"}}
	got, err := p.UpdateStatus(context.Background(), core.Transition{TaskID: "id", ExpectedVersion: "1", From: "todo", To: "doing"})
	if err != nil || got.Status != "doing" || got.Version != "3" {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestArchiveTasksChecksCompletion(t *testing.T) {
	f := &fakeClient{version: "1", status: "doing"}
	p := Provider{Client: f, StatusMap: map[string]string{"todo": "todo", "doing": "doing", "已关闭": "done"}}
	if err := p.ArchiveTasks(context.Background(), "iteration", []string{"id"}); err == nil {
		t.Fatal("unfinished task accepted")
	}
	f.status = "已关闭"
	if err := p.ArchiveTasks(context.Background(), "iteration", []string{"id"}); err != nil {
		t.Fatal(err)
	}
}

type captureCreateClient struct {
	args         map[string]any
	ignoreParent bool
}

func (f *captureCreateClient) Call(_ context.Context, name string, args any, out any) error {
	var data any
	switch name {
	case "get_issue_types":
		data = map[string]any{"issueTypes": []map[string]string{{"id": "type", "name": "子任务"}}, "pageInfo": map[string]any{"hasNextPage": false}}
	case "create_new_issue":
		f.args = args.(map[string]any)
		data = map[string]any{"result": "SUCCESS", "data": map[string]string{"id": "id"}}
	case "get_issue_details":
		parent := ""
		if !f.ignoreParent && f.args != nil {
			parent, _ = f.args["parentID"].(string)
		}
		data = map[string]any{"result": "SUCCESS", "data": map[string]any{"id": "id", "title": "task", "parent": map[string]string{"id": parent}, "sprint": map[string]string{"id": "sprint"}, "issueType": map[string]string{"id": "type"}, "status": map[string]string{"id": "todo"}, "serverUpdateStamp": 1}}
	default:
		return errors.New("unexpected tool")
	}
	b, err := json.Marshal(data)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, out)
}
func TestCreateInIterationSendsSprintAndDescription(t *testing.T) {
	f := &captureCreateClient{}
	p := Provider{Client: f, ProjectID: "project", IssueTypeID: "type", StatusMap: map[string]string{"todo": "todo"}}
	if _, err := p.CreateInIteration(context.Background(), core.Task{Title: "task"}, core.ProviderIteration{}); err == nil || f.args != nil {
		t.Fatal("missing iteration accepted")
	}
	_, err := p.CreateInIteration(context.Background(), core.Task{Title: "task", Description: "description"}, core.ProviderIteration{ID: "sprint"})
	if err != nil {
		t.Fatal(err)
	}
	fields := f.args["fieldValues"].([]map[string]any)
	if len(fields) != 2 || fields[0]["fieldID"] != "field011" || fields[0]["value"] != "sprint" || fields[1]["value"] != "description" {
		t.Fatalf("unexpected fields: %#v", fields)
	}
}

type mappedWorkflowClient struct {
	workflow           []map[string]string
	calls              []string
	statusID, category string
}

func (f *mappedWorkflowClient) Call(_ context.Context, name string, args any, out any) error {
	f.calls = append(f.calls, name)
	var value any
	switch name {
	case "get_issue_details":
		value = map[string]any{"result": "SUCCESS", "data": map[string]any{"id": "id", "title": "task", "status": map[string]string{"id": f.statusID, "category": f.category}, "serverUpdateStamp": 1}}
	case "get_issue_executable_workflows":
		value = map[string]any{"result": "SUCCESS", "data": f.workflow}
	case "execute_issue_workflow":
		f.statusID = "work"
		f.category = "in_progress"
		value = map[string]any{"result": "SUCCESS"}
	default:
		return errors.New("unexpected tool")
	}
	b, _ := json.Marshal(value)
	return json.Unmarshal(b, out)
}
func TestUnifiedStatusMappingAndWorkflow(t *testing.T) {
	cases := []struct {
		name      string
		mapping   map[string]string
		workflows []map[string]string
		wantErr   bool
	}{
		{"unique", map[string]string{"work": "doing", "closed": "done"}, []map[string]string{{"id": "w", "start": "initial", "end": "work"}, {"id": "c", "start": "initial", "end": "closed"}}, false},
		{"ambiguous", map[string]string{"work": "doing", "other": "doing"}, []map[string]string{{"id": "w", "start": "initial", "end": "work"}, {"id": "o", "start": "initial", "end": "other"}}, true},
		{"unmapped", map[string]string{"work": "doing"}, []map[string]string{{"id": "w", "start": "initial", "end": "work"}, {"id": "o", "start": "initial", "end": "unknown"}}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := &mappedWorkflowClient{statusID: "initial", category: "to_do", workflow: tc.workflows}
			p := Provider{Client: f, StatusMap: tc.mapping}
			got, err := p.UpdateStatus(context.Background(), core.Transition{TaskID: "id", ExpectedVersion: "1", From: "todo", To: "doing"})
			if (err != nil) != tc.wantErr {
				t.Fatalf("task=%+v err=%v", got, err)
			}
			executed := false
			for _, c := range f.calls {
				if c == "execute_issue_workflow" {
					executed = true
				}
			}
			if executed == tc.wantErr {
				t.Fatalf("unexpected execute: %v", f.calls)
			}
			if !tc.wantErr && (got.Status != "doing") {
				t.Fatalf("unexpected task: %+v", got)
			}
		})
	}
}
func TestStatusCategoryAndOverride(t *testing.T) {
	p := Provider{StatusMap: map[string]string{"special": "done"}}
	for _, tc := range []struct {
		id, category, want string
		fail               bool
	}{{"a", "to_do", "todo", false}, {"b", "in_progress", "doing", false}, {"c", "done", "done", false}, {"special", "to_do", "done", false}, {"unknown", "other", "", true}} {
		got, err := p.mapStatus(tc.id, tc.category)
		if string(got) != tc.want || (err != nil) != tc.fail {
			t.Errorf("%+v: %q %v", tc, got, err)
		}
	}
}

func TestStatusMappingFlagValidation(t *testing.T) {
	m := statusMappings{}
	for _, value := range []string{"a=todo", "b=doing", "c=done", "a=todo"} {
		if err := m.Set(value); err != nil {
			t.Fatalf("%q: %v", value, err)
		}
	}
	for _, value := range []string{"a=done", "bad", "=todo", "b=other"} {
		if err := m.Set(value); err == nil {
			t.Fatalf("accepted %q", value)
		}
	}
}

func TestCreateSendsParentAndDetectsMismatch(t *testing.T) {
	f := &captureCreateClient{}
	p := Provider{Client: f, ProjectID: "project", IssueTypeID: "type", StatusMap: map[string]string{"todo": "todo"}}
	got, err := p.CreateInIteration(context.Background(), core.Task{Title: "child", ParentID: "parent"}, core.ProviderIteration{ID: "sprint"})
	if err != nil || got.ParentID != "parent" || f.args["parentID"] != "parent" {
		t.Fatalf("task=%+v args=%v error=%v", got, f.args, err)
	}
	f.ignoreParent = true
	_, err = p.CreateInIteration(context.Background(), core.Task{Title: "child", ParentID: "parent"}, core.ProviderIteration{ID: "sprint"})
	if err == nil || !strings.Contains(err.Error(), "id") || !strings.Contains(err.Error(), "reconcile") {
		t.Fatalf("missing mismatch information: %v", err)
	}
}

type deniedClient struct{}

func (deniedClient) Call(_ context.Context, _ string, _ any, out any) error {
	return json.Unmarshal([]byte(`{"result":"FAIL","errorCode":"AccessDenied","errorMsg":"AccessDenied task"}`), out)
}
func TestGetReportsONESAccessFailure(t *testing.T) {
	_, err := (Provider{Client: deniedClient{}}).Get(context.Background(), "missing")
	if err == nil || !strings.Contains(err.Error(), "missing") || !strings.Contains(err.Error(), "AccessDenied task") {
		t.Fatalf("error = %v", err)
	}
}
func TestExplicitWorkflowSelection(t *testing.T) {
	for _, tc := range []struct {
		id string
		ok bool
	}{{"w", true}, {"invalid", false}, {"", false}} {
		f := &mappedWorkflowClient{statusID: "initial", category: "to_do", workflow: []map[string]string{{"id": "w", "start": "initial", "end": "work"}, {"id": "o", "start": "initial", "end": "other"}}}
		p := Provider{Client: f, StatusMap: map[string]string{"work": "doing", "other": "doing"}, Workflow: WorkflowConfig{Transitions: map[string]string{"doing": tc.id}}}
		_, err := p.UpdateStatus(context.Background(), core.Transition{TaskID: "id", ExpectedVersion: "1", From: "todo", To: "doing"})
		if (err == nil) != tc.ok {
			t.Fatalf("workflow %q: %v", tc.id, err)
		}
	}
}
