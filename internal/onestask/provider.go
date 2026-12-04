// Package onestask adapts ONES MCP tools to the task provider contract.
package onestask

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"mpcm/internal/core"
)

// Client invokes an MCP tool and decodes its structured result into out.
type Client interface {
	Call(context.Context, string, any, any) error
}
type Provider struct {
	Client                 Client
	ProjectID, IssueTypeID string
}

var _ core.TaskProvider = Provider{}

type detail struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Description string `json:"description"`
	Status      struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"status"`
	ServerUpdateStamp json.Number `json:"serverUpdateStamp"`
}
type detailResult struct {
	Result  string `json:"result"`
	Message string `json:"message"`
	Data    detail `json:"data"`
}

func check(result, message string) error {
	if result != "" && result != "SUCCESS" {
		return fmt.Errorf("ONES request failed: %s", message)
	}
	return nil
}
func (p Provider) Get(ctx context.Context, id string) (core.Task, error) {
	if p.Client == nil {
		return core.Task{}, errors.New("ONES MCP client not configured")
	}
	var r detailResult
	if err := p.Client.Call(ctx, "get_issue_details", map[string]any{"issueID": id}, &r); err != nil {
		return core.Task{}, err
	}
	if err := check(r.Result, r.Message); err != nil {
		return core.Task{}, err
	}
	if r.Data.ID != id || r.Data.ServerUpdateStamp == "" {
		return core.Task{}, errors.New("ONES returned incomplete task or version")
	}
	return core.Task{ID: r.Data.ID, Title: r.Data.Title, Description: r.Data.Description, Status: r.Data.Status.ID, Version: r.Data.ServerUpdateStamp.String()}, nil
}
func (p Provider) List(ctx context.Context) ([]core.Task, error) {
	if p.Client == nil || p.ProjectID == "" {
		return nil, errors.New("ONES client and project ID required")
	}
	if strings.ContainsAny(p.ProjectID, "'\\") {
		return nil, errors.New("invalid ONES project ID")
	}
	if err := p.Client.Call(ctx, "get_onesql_grammar_help", map[string]any{}, nil); err != nil {
		return nil, err
	}
	out := []core.Task{}
	cursor := ""
	seen := map[string]bool{}
	for {
		if seen[cursor] {
			return nil, errors.New("ONES pagination cursor repeated")
		}
		seen[cursor] = true
		var r struct {
			Result  string `json:"result"`
			Message string `json:"message"`
			Data    []struct {
				Item struct {
					UUID string `json:"uuid"`
				} `json:"item"`
			} `json:"data"`
			PageInfo struct {
				HasNext bool   `json:"has_next_page"`
				End     string `json:"end_cursor"`
			} `json:"page_info"`
		}
		if strings.ContainsAny(cursor, "'\\") {
			return nil, errors.New("invalid ONES cursor")
		}
		q := fmt.Sprintf("SELECT uuid, field001 FROM issue WHERE v$cursor > '%s' AND field006 = '%s' LIMIT 1000, 50", cursor, p.ProjectID)
		if err := p.Client.Call(ctx, "query_issues_by_onesql", map[string]any{"query": q}, &r); err != nil {
			return nil, err
		}
		if err := check(r.Result, r.Message); err != nil {
			return nil, err
		}
		for _, row := range r.Data {
			t, err := p.Get(ctx, row.Item.UUID)
			if err != nil {
				return nil, err
			}
			out = append(out, t)
		}
		if !r.PageInfo.HasNext {
			return out, nil
		}
		if r.PageInfo.End == "" {
			return nil, errors.New("ONES missing pagination cursor")
		}
		cursor = r.PageInfo.End
	}
}
func (p Provider) Create(ctx context.Context, t core.Task) (core.Task, error) {
	if p.Client == nil || p.ProjectID == "" || p.IssueTypeID == "" || t.Title == "" {
		return core.Task{}, errors.New("ONES client, project, issue type and title required")
	}
	if t.ID != "" || t.Version != "" || t.Status != "" {
		return core.Task{}, errors.New("task ID, status and version are assigned by ONES")
	}
	args := map[string]any{"projectID": p.ProjectID, "issueTypeID": p.IssueTypeID, "title": t.Title}
	if t.Description != "" {
		args["fieldValues"] = []map[string]any{{"fieldID": "field002", "value": t.Description}}
	}
	var r struct {
		Result  string `json:"result"`
		Message string `json:"message"`
		Data    struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := p.Client.Call(ctx, "create_new_issue", args, &r); err != nil {
		return core.Task{}, err
	}
	if err := check(r.Result, r.Message); err != nil {
		return core.Task{}, err
	}
	if r.Data.ID == "" {
		return core.Task{}, errors.New("ONES create result missing issue ID; result requires reconciliation")
	}
	return p.Get(ctx, r.Data.ID)
}
func (p Provider) UpdateStatus(ctx context.Context, tr core.Transition) (core.Task, error) {
	current, err := p.Get(ctx, tr.TaskID)
	if err != nil {
		return core.Task{}, err
	}
	if current.Version != tr.ExpectedVersion || current.Status != tr.From {
		return core.Task{}, core.NotApplied(errors.New("version or status conflict"))
	}
	var workflows struct {
		Result  string `json:"result"`
		Message string `json:"message"`
		Data    []struct {
			ID    string `json:"id"`
			Start string `json:"start"`
			End   string `json:"end"`
		} `json:"data"`
	}
	if err = p.Client.Call(ctx, "get_issue_executable_workflows", map[string]any{"issueID": tr.TaskID}, &workflows); err != nil {
		return core.Task{}, err
	}
	if err = check(workflows.Result, workflows.Message); err != nil {
		return core.Task{}, err
	}
	matches := []string{}
	for _, w := range workflows.Data {
		if w.Start == tr.From && w.End == tr.To {
			matches = append(matches, w.ID)
		}
	}
	if len(matches) != 1 {
		return core.Task{}, fmt.Errorf("expected one matching workflow; found %s", strconv.Itoa(len(matches)))
	}
	// Re-read after workflow discovery to narrow the check-to-write interval.
	current, err = p.Get(ctx, tr.TaskID)
	if err != nil {
		return core.Task{}, err
	}
	if current.Version != tr.ExpectedVersion || current.Status != tr.From {
		return core.Task{}, core.NotApplied(errors.New("version or status conflict"))
	}
	var result struct {
		Result  string `json:"result"`
		Message string `json:"message"`
	}
	if err = p.Client.Call(ctx, "execute_issue_workflow", map[string]any{"issueID": tr.TaskID, "id": matches[0]}, &result); err != nil {
		return core.Task{}, err
	}
	if err = check(result.Result, result.Message); err != nil {
		return core.Task{}, err
	}
	return p.Get(ctx, tr.TaskID)
}

// ArchiveTasks verifies completion; ONES tasks are retained unchanged.
func (p Provider) ArchiveTasks(ctx context.Context, iteration string, ids []string) error {
	if iteration == "" {
		return core.NotApplied(errors.New("iteration ID required"))
	}
	return core.NotApplied(core.CheckIterationTasksComplete(ctx, p, ids))
}

var _ core.TaskArchiveProvider = Provider{}

func (p Provider) IsTaskComplete(ctx context.Context, id string) (bool, error) {
	if p.Client == nil {
		return false, errors.New("ONES MCP client not configured")
	}
	var r detailResult
	if err := p.Client.Call(ctx, "get_issue_details", map[string]any{"issueID": id}, &r); err != nil {
		return false, err
	}
	if err := check(r.Result, r.Message); err != nil {
		return false, err
	}
	if r.Data.ID != id || r.Data.Status.Name == "" {
		return false, errors.New("ONES returned incomplete task status")
	}
	return r.Data.Status.Name == "已关闭", nil
}
