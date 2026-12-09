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

func TestSubtaskCompletionDoesNotUpdateParent(t *testing.T) {
	f := &completionClient{siblings: []string{"task"}, states: map[string]string{"task": "work"}, parentType: "reqtype", parentStatus: "doing"}
	p := Provider{Client: f, ProjectID: "project", IssueTypeID: "subtype", StatusMap: map[string]string{"done": "done"}}
	task, err := p.UpdateStatus(context.Background(), core.Transition{TaskID: "task", ExpectedVersion: "1", From: core.StatusDoing, To: core.StatusDone})
	if err != nil || task.Status != core.StatusDone || f.writes != 0 || f.parentStatus != "doing" {
		t.Fatalf("task=%+v parent=%s writes=%d err=%v", task, f.parentStatus, f.writes, err)
	}
}
