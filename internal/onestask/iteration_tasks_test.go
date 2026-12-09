package onestask

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"mpcm/internal/core"
	"strings"
	"testing"
)

type workflowClient struct {
	calls     []string
	created   []map[string]any
	failQuery bool
	tooMany   bool
	reviewing bool
}

func (f *workflowClient) Call(_ context.Context, name string, args any, out any) error {
	f.calls = append(f.calls, name)
	a := args.(map[string]any)
	var data any
	switch name {
	case "get_issue_types":
		data = map[string]any{"issueTypes": []map[string]string{{"id": "reqtype", "name": "需求"}, {"id": "subtype", "name": "子任务"}}, "pageInfo": map[string]any{"hasNextPage": false}}
	case "get_onesql_grammar_help":
		return nil
	case "query_issues_by_onesql":
		if f.failQuery {
			return fmt.Errorf("query failure")
		}
		q := a["query"].(string)
		if !strings.Contains(q, "field011 = 'sprint'") || !strings.Contains(q, "field006 = 'project'") {
			return fmt.Errorf("missing scope: %s", q)
		}
		id := "task1"
		if strings.Contains(q, "field007 = 'reqtype'") {
			id = "req1"
		}
		total := 1
		if f.tooMany {
			total = 1001
		}
		data = map[string]any{"data": []any{map[string]any{"item": map[string]string{"uuid": id}}}, "page_info": map[string]any{"has_next_page": false, "total_count": total}}
	case "get_issue_details":
		id := a["issueID"].(string)
		parent := "req1"
		title := "task"
		description := ""
		if id == "req1" {
			parent = ""
			title = "requirement"
			description = "requirements details"
		}
		if id == "new" && len(f.created) > 0 {
			parent, _ = f.created[len(f.created)-1]["parentID"].(string)
		}
		issueType := "subtype"
		if id == "req1" {
			issueType = "reqtype"
		}
		if id == "new" && len(f.created) > 0 {
			issueType, _ = f.created[len(f.created)-1]["issueTypeID"].(string)
		}
		status := "todo"
		statusName := "待办"
		if id == "req1" && f.reviewing {
			status = "review"
			statusName = "方案设计中"
		}
		data = map[string]any{"result": "SUCCESS", "data": map[string]any{"id": id, "title": title, "descriptionText": description, "parent": map[string]string{"id": parent}, "sprint": map[string]string{"id": "sprint"}, "project": map[string]string{"id": "project"}, "issueType": map[string]string{"id": issueType}, "status": map[string]string{"id": status, "name": statusName, "category": "to_do"}, "serverUpdateStamp": 1}}
	case "get_issue_status":
		data = map[string]any{"data": []map[string]string{{"uuid": "review", "name": "方案设计中"}}}
	case "get_issue_executable_workflows":
		data = map[string]any{"data": []map[string]string{{"id": "wf", "start": "todo", "end": "review"}}}
	case "execute_issue_workflow":
		f.reviewing = true
		data = map[string]any{"result": "SUCCESS"}
	case "create_new_issue":
		f.created = append(f.created, a)
		data = map[string]any{"result": "SUCCESS", "data": map[string]string{"id": "new"}}
	default:
		return fmt.Errorf("unexpected %s", name)
	}
	if out == nil {
		return nil
	}
	b, _ := json.Marshal(data)
	return json.Unmarshal(b, out)
}
func TestIterationRequirementAndTaskQueries(t *testing.T) {
	f := &workflowClient{}
	p := Provider{Client: f, ProjectID: "project", IssueTypeID: "subtype"}
	ctx := context.Background()
	reqs, err := p.ListRequirements(ctx, core.ProviderIteration{ID: "sprint"})
	if err != nil || len(reqs) != 1 || reqs[0].Description != "requirements details" {
		t.Fatalf("%+v %v", reqs, err)
	}
	tasks, err := p.ListInIteration(ctx, core.ProviderIteration{ID: "sprint"})
	if err != nil || len(tasks) != 2 || tasks[0].ID != "req1" || tasks[0].Type != core.TaskRequirement || tasks[1].ID != "task1" || tasks[1].Type != core.TaskSubtask || tasks[1].ParentID != "req1" {
		t.Fatalf("%+v %v", tasks, err)
	}
	f.tooMany = true
	if _, err = p.ListInIteration(ctx, core.ProviderIteration{ID: "sprint"}); err == nil || !strings.Contains(err.Error(), "1000") {
		t.Fatalf("cap accepted: %v", err)
	}
	if _, err = p.ListInIteration(ctx, core.ProviderIteration{ID: "bad'"}); err == nil {
		t.Fatal("unsafe ID accepted")
	}
}
func TestWrongTaskTypeRejectedBeforeWrites(t *testing.T) {
	f := &workflowClient{}
	p := Provider{Client: f, ProjectID: "project", IssueTypeID: "reqtype"}
	_, err := p.CreateInIteration(context.Background(), core.Task{Title: "x", ParentID: "req1"}, core.ProviderIteration{ID: "sprint"})
	if err == nil || len(f.created) != 0 {
		t.Fatalf("wrong type accepted: %v", err)
	}
}

type paginationClient struct {
	calls    int
	repeated bool
}

func (p *paginationClient) Call(_ context.Context, name string, args any, out any) error {
	if name == "get_onesql_grammar_help" {
		return nil
	}
	if name != "query_issues_by_onesql" {
		return fmt.Errorf("unexpected %s", name)
	}
	p.calls++
	query := args.(map[string]any)["query"].(string)
	id := "a"
	more := true
	cursor := "cursor1"
	if p.calls > 1 {
		id = "b"
		more = p.repeated
		if p.repeated {
			cursor = "cursor1"
		} else {
			cursor = "cursor2"
		}
		if !strings.Contains(query, "v$cursor > 'cursor1'") {
			return fmt.Errorf("wrong cursor: %s", query)
		}
	}
	value := map[string]any{"data": []any{map[string]any{"item": map[string]string{"uuid": id}}}, "page_info": map[string]any{"has_next_page": more, "end_cursor": cursor, "total_count": 2}}
	raw, _ := json.Marshal(value)
	return json.Unmarshal(raw, out)
}
func TestIterationQueryPaginationAndRepeatedCursor(t *testing.T) {
	f := &paginationClient{}
	p := Provider{Client: f, ProjectID: "project"}
	ids, err := p.issueIDsInIteration(context.Background(), "sprint", "type")
	if err != nil || strings.Join(ids, ",") != "a,b" {
		t.Fatalf("%v %v", ids, err)
	}
	f = &paginationClient{repeated: true}
	p.Client = f
	if _, err = p.issueIDsInIteration(context.Background(), "sprint", "type"); err == nil {
		t.Fatal("repeated cursor accepted")
	}
}

func TestLegacyRequirementWritesRejected(t *testing.T) {
	for _, action := range []string{"approve", "reconcile"} {
		f := &workflowClient{}
		var out bytes.Buffer
		err := commandWithInput(context.Background(), []string{"requirement", action, "--iteration", "sprint"}, map[string]string{"project": "project"}, strings.NewReader(""), &out, f)
		if err == nil || len(f.created) != 0 || len(f.calls) != 0 {
			t.Fatalf("%s: calls=%v error=%v", action, f.calls, err)
		}
	}
}
