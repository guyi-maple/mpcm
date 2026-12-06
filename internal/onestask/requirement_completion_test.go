package onestask

import (
	"context"
	"encoding/json"
	"fmt"
	"mpcm/internal/core"
	"strings"
	"testing"
)

type completionClient struct {
	siblings       []string
	states         map[string]string
	parentType     string
	parentStatus   string
	count          int
	failQuery      bool
	writes         int
	parentWriteErr bool
	childCount     *int
	customDone     bool
}

func (f *completionClient) Call(_ context.Context, name string, args any, out any) error {
	a := args.(map[string]any)
	var v any
	switch name {
	case "get_issue_details":
		id := a["issueID"].(string)
		typ := "subtype"
		parent := "req"
		status := f.states[id]
		category := "done"
		statusName := "已完成"
		if status == "todo" {
			category = "to_do"
			statusName = "待办"
		}
		if status == "work" {
			category = "in_progress"
			statusName = "进行中"
		}
		if id == "req" {
			typ = f.parentType
			parent = ""
			status = f.parentStatus
			statusName = map[string]string{"doing": "研发中", "finished": "研发完成", "custom": "开发完毕"}[status]
			category = "in_progress"
		}
		count := len(f.siblings)
		if f.childCount != nil {
			count = *f.childCount
		}
		v = map[string]any{"result": "SUCCESS", "data": map[string]any{"id": id, "project": map[string]string{"id": "project"}, "issueType": map[string]string{"id": typ}, "parent": map[string]string{"id": parent}, "status": map[string]string{"id": status, "name": statusName, "category": category}, "serverUpdateStamp": 1, "subIssueCount": count}}
	case "get_issue_types":
		v = map[string]any{"issueTypes": []map[string]string{{"id": "reqtype", "name": "需求"}, {"id": "subtype", "name": "子任务"}}}
	case "get_onesql_grammar_help":
		return nil
	case "query_issues_by_onesql":
		f.count++
		if f.failQuery {
			return fmt.Errorf("query failed")
		}
		q := a["query"].(string)
		if !strings.Contains(q, "field014 = 'req'") || !strings.Contains(q, "field007 = 'subtype'") {
			return fmt.Errorf("query scope invalid: %s", q)
		}
		rows := []any{}
		for _, id := range f.siblings {
			rows = append(rows, map[string]any{"item": map[string]string{"uuid": id}})
		}
		v = map[string]any{"data": rows, "page_info": map[string]any{"has_next_page": false, "total_count": len(rows)}}
	case "get_issue_status":
		v = map[string]any{"data": []map[string]string{{"uuid": "finished", "name": "研发完成"}, {"uuid": "custom", "name": "开发完毕"}}}
	case "get_issue_executable_workflows":
		if a["issueID"] == "task" {
			v = map[string]any{"data": []map[string]string{{"id": "task-wf", "start": "work", "end": "done"}}}
		} else {
			end := "finished"
			if f.customDone {
				end = "custom"
			}
			v = map[string]any{"data": []map[string]string{{"id": "wf", "start": "doing", "end": end}}}
		}
	case "execute_issue_workflow":
		if a["issueID"] == "task" {
			f.states["task"] = "done"
			v = map[string]any{"result": "SUCCESS"}
			break
		}
		f.writes++
		if f.parentWriteErr {
			return fmt.Errorf("lost response")
		}
		f.parentStatus = "finished"
		if f.customDone {
			f.parentStatus = "custom"
		}
		v = map[string]any{"result": "SUCCESS"}
	default:
		return fmt.Errorf("unexpected %s", name)
	}
	b, _ := json.Marshal(v)
	return json.Unmarshal(b, out)
}

func TestCompletionUsesConfiguredDevelopmentDoneName(t *testing.T) {
	f := &completionClient{siblings: []string{"task"}, states: map[string]string{"task": "done"}, parentType: "reqtype", parentStatus: "doing", customDone: true}
	p := Provider{Client: f, ProjectID: "project", IssueTypeID: "subtype", Workflow: WorkflowConfig{Names: map[string]string{"development_done": "开发完毕"}}}
	if err := p.completeRequirementIfReady(context.Background(), "req", "task"); err != nil || f.parentStatus != "custom" {
		t.Fatalf("status=%q err=%v", f.parentStatus, err)
	}
}

func TestCompletionRejectsInvisibleChildren(t *testing.T) {
	count := 2
	f := &completionClient{siblings: []string{"task"}, states: map[string]string{"task": "done"}, parentType: "reqtype", parentStatus: "doing", childCount: &count}
	err := (Provider{Client: f, ProjectID: "project", IssueTypeID: "subtype"}).completeRequirementIfReady(context.Background(), "req", "task")
	if err == nil || f.writes != 0 || !strings.Contains(err.Error(), "visibility") {
		t.Fatalf("err=%v writes=%d", err, f.writes)
	}
}

func TestTaskCompletionTriggersRequirementAndReportsPartialFailure(t *testing.T) {
	for _, fail := range []bool{false, true} {
		f := &completionClient{siblings: []string{"task"}, states: map[string]string{"task": "work"}, parentType: "reqtype", parentStatus: "doing", parentWriteErr: fail}
		p := Provider{Client: f, ProjectID: "project", IssueTypeID: "subtype", StatusMap: map[string]string{"done": "done"}}
		_, err := p.UpdateStatus(context.Background(), core.Transition{TaskID: "task", ExpectedVersion: "1", From: "doing", To: "done"})
		if (err != nil) != fail || f.states["task"] != "done" || f.writes != 1 {
			t.Fatalf("fail=%v err=%v client=%+v", fail, err, f)
		}
		if fail && (!strings.Contains(err.Error(), "task \"task\" completed") || !strings.Contains(err.Error(), "requirement reconcile")) {
			t.Fatal(err)
		}
	}
}
func TestCompleteOnlyDirectRequirementWhenAllSiblingsDone(t *testing.T) {
	for _, tc := range []struct {
		name       string
		siblings   []string
		states     map[string]string
		typ        string
		fail       bool
		wantErr    bool
		wantWrites int
	}{
		{"all done", []string{"task", "other"}, map[string]string{"task": "done", "other": "done"}, "reqtype", false, false, 1},
		{"other incomplete", []string{"task", "other"}, map[string]string{"task": "done", "other": "todo"}, "reqtype", false, false, 0},
		{"parent is subtask", nil, nil, "subtype", false, false, 0},
		{"missing task", []string{"other"}, map[string]string{"other": "done"}, "reqtype", false, true, 0},
		{"query failure", nil, nil, "reqtype", true, true, 0},
		{"no siblings", nil, nil, "reqtype", false, true, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &completionClient{siblings: tc.siblings, states: tc.states, parentType: tc.typ, parentStatus: "doing", failQuery: tc.fail}
			p := Provider{Client: f, ProjectID: "project", IssueTypeID: "subtype"}
			err := p.completeRequirementIfReady(context.Background(), "req", "task")
			if (err != nil) != tc.wantErr || f.writes != tc.wantWrites {
				t.Fatalf("err=%v writes=%d", err, f.writes)
			}
			if tc.typ == "subtype" && f.count != 0 {
				t.Fatal("queried descendants of nested task")
			}
		})
	}
}
func TestCompletionRecoveryIsIdempotent(t *testing.T) {
	f := &completionClient{siblings: []string{"task"}, states: map[string]string{"task": "done"}, parentType: "reqtype", parentStatus: "finished"}
	p := Provider{Client: f, ProjectID: "project", IssueTypeID: "subtype"}
	if err := p.completeRequirementIfReady(context.Background(), "req", "task"); err != nil || f.writes != 0 {
		t.Fatalf("%v writes=%d", err, f.writes)
	}
}

type pagedSiblingClient struct {
	responses []string
	i         int
}

func (f *pagedSiblingClient) Call(_ context.Context, name string, _ any, out any) error {
	if name == "get_onesql_grammar_help" {
		return nil
	}
	if name != "query_issues_by_onesql" || f.i >= len(f.responses) {
		return fmt.Errorf("unexpected call %s", name)
	}
	raw := f.responses[f.i]
	f.i++
	return json.Unmarshal([]byte(raw), out)
}
func TestDirectSubtasksPaginationRejectsIncompleteResults(t *testing.T) {
	for _, tc := range []struct {
		name   string
		pages  []string
		want   int
		failed bool
	}{
		{"two pages", []string{`{"data":[{"item":{"uuid":"a"}}],"page_info":{"total_count":2,"has_next_page":true,"end_cursor":"c"}}`, `{"data":[{"item":{"uuid":"b"}}],"page_info":{"total_count":2,"has_next_page":false}}`}, 2, false},
		{"missing total", []string{`{"data":[],"page_info":{"has_next_page":false}}`}, 0, true},
		{"truncated", []string{`{"data":[{"item":{"uuid":"a"}}],"page_info":{"total_count":2,"has_next_page":false}}`}, 0, true},
		{"over cap", []string{`{"data":[],"page_info":{"total_count":1001,"has_next_page":false}}`}, 0, true},
		{"duplicate", []string{`{"data":[{"item":{"uuid":"a"}},{"item":{"uuid":"a"}}],"page_info":{"total_count":2}}`}, 0, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &pagedSiblingClient{responses: tc.pages}
			ids, err := (Provider{Client: f, ProjectID: "project", IssueTypeID: "subtype"}).directSubtaskIDs(context.Background(), "req")
			if (err != nil) != tc.failed || (!tc.failed && len(ids) != tc.want) {
				t.Fatalf("ids=%v err=%v", ids, err)
			}
		})
	}
}
