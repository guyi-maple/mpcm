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
	StatusMap              map[string]string
	Workflow               WorkflowConfig
}

var _ core.TaskProvider = Provider{}

func (Provider) SupportsWorkflowSelection() {}

type detail struct {
	ID              string `json:"id"`
	Title           string `json:"title"`
	Description     string `json:"description"`
	DescriptionText string `json:"descriptionText"`
	Parent          struct {
		ID string `json:"id"`
	} `json:"parent"`
	Sprint struct {
		ID string `json:"id"`
	} `json:"sprint"`
	Project struct {
		ID string `json:"id"`
	} `json:"project"`
	IssueType struct {
		ID string `json:"id"`
	} `json:"issueType"`
	SubIssueCount *int `json:"subIssueCount"`
	Status        struct {
		ID       string `json:"id"`
		Name     string `json:"name"`
		Category string `json:"category"`
	} `json:"status"`
	ServerUpdateStamp json.Number `json:"serverUpdateStamp"`
}
type detailResult struct {
	Result    string `json:"result"`
	Message   string `json:"message"`
	ErrorMsg  string `json:"errorMsg"`
	ErrorCode string `json:"errorCode"`
	Data      detail `json:"data"`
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
		if r.ErrorMsg != "" || r.ErrorCode != "" {
			return core.Task{}, fmt.Errorf("ONES task %q: %s (%s)", id, r.ErrorMsg, r.ErrorCode)
		}
		return core.Task{}, fmt.Errorf("ONES task %q: %w", id, err)
	}
	if r.Data.ID != id || r.Data.ServerUpdateStamp == "" {
		return core.Task{}, errors.New("ONES returned incomplete task or version")
	}
	if p.IssueTypeID != "" && r.Data.IssueType.ID != p.IssueTypeID {
		return core.Task{}, fmt.Errorf("ONES work item %q is not configured task type %q", id, p.IssueTypeID)
	}
	status, err := p.mapStatus(r.Data.Status.ID, r.Data.Status.Category)
	if err != nil {
		return core.Task{}, err
	}
	description := r.Data.Description
	if description == "" {
		description = r.Data.DescriptionText
	}
	return core.Task{ID: r.Data.ID, ParentID: r.Data.Parent.ID, ProviderIterationID: r.Data.Sprint.ID, Title: r.Data.Title, Description: description, Status: status, ProviderStatus: r.Data.Status.ID, Version: r.Data.ServerUpdateStamp.String()}, nil
}

// 显式映射优先；ONES 自带的状态分类可作为读取状态的默认映射。
func (p Provider) mapStatus(id, category string) (string, error) {
	if status, ok := p.StatusMap[id]; ok {
		if core.ValidTaskStatus(status) {
			return status, nil
		}
		return "", fmt.Errorf("invalid mapping for ONES status %q", id)
	}
	switch category {
	case "to_do":
		return core.StatusTodo, nil
	case "in_progress":
		return core.StatusDoing, nil
	case "done":
		return core.StatusDone, nil
	}
	return "", fmt.Errorf("unmapped ONES status %q (category %q); reconnect with --status-map %s=todo|doing|done", id, category, id)
}
func (p Provider) List(ctx context.Context) ([]core.Task, error) {
	if p.Client == nil || p.ProjectID == "" || p.IssueTypeID == "" {
		return nil, errors.New("ONES client, project and task type required")
	}
	if err := p.ValidateTaskType(ctx); err != nil {
		return nil, err
	}
	if strings.ContainsAny(p.ProjectID, "'\\") || strings.ContainsAny(p.IssueTypeID, "'\\") {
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
		q := fmt.Sprintf("SELECT uuid, field001 FROM issue WHERE v$cursor > '%s' AND field006 = '%s' AND field007 = '%s' LIMIT 1000, 50", cursor, p.ProjectID, p.IssueTypeID)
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
	return core.Task{}, core.NotApplied(errors.New("ONES task creation requires a provider iteration"))
}

func (p Provider) CreateInIteration(ctx context.Context, t core.Task, iteration core.ProviderIteration) (core.Task, error) {
	if strings.TrimSpace(iteration.ID) == "" {
		return core.Task{}, core.NotApplied(errors.New("ONES iteration ID required"))
	}
	if p.Client == nil || p.ProjectID == "" || p.IssueTypeID == "" || t.Title == "" {
		return core.Task{}, errors.New("ONES client, project, issue type and title required")
	}
	if t.ID != "" || t.Version != "" || t.Status != "" {
		return core.Task{}, errors.New("task ID, status and version are assigned by ONES")
	}
	if err := p.ValidateTaskType(ctx); err != nil {
		return core.Task{}, core.NotApplied(err)
	}
	args := map[string]any{"projectID": p.ProjectID, "issueTypeID": p.IssueTypeID, "title": t.Title}
	if t.ParentID != "" {
		args["parentID"] = t.ParentID
	}
	fields := []map[string]any{{"fieldID": "field011", "value": iteration.ID}}
	if t.Description != "" {
		fields = append(fields, map[string]any{"fieldID": "field002", "value": t.Description})
	}
	args["fieldValues"] = fields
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
	created, err := p.Get(ctx, r.Data.ID)
	if err != nil {
		return core.Task{}, fmt.Errorf("ONES task %q created, but reading its status failed; reconcile before retrying: %w", r.Data.ID, err)
	}
	if created.ProviderIterationID != iteration.ID {
		return core.Task{}, fmt.Errorf("ONES task %q created but iteration is %q instead of %q; reconcile before retrying", r.Data.ID, created.ProviderIterationID, iteration.ID)
	}
	if created.ParentID != t.ParentID {
		return core.Task{}, fmt.Errorf("ONES task %q created but parent is %q instead of %q; reconcile before retrying", r.Data.ID, created.ParentID, t.ParentID)
	}
	return created, nil
}
func (p Provider) UpdateStatus(ctx context.Context, tr core.Transition) (core.Task, error) {
	current, err := p.Get(ctx, tr.TaskID)
	if err != nil {
		return core.Task{}, err
	}
	if !core.ValidTaskStatus(tr.From) || !core.ValidTaskStatus(tr.To) || tr.From == tr.To {
		return core.Task{}, core.NotApplied(errors.New("invalid unified status transition"))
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
		if w.Start != current.ProviderStatus {
			continue
		}
		target, ok := p.StatusMap[w.End]
		if !ok || !core.ValidTaskStatus(target) {
			return core.Task{}, core.NotApplied(fmt.Errorf("unmapped ONES workflow target %q; reconnect with --status-map %s=todo|doing|done", w.End, w.End))
		}
		if target == tr.To && (tr.WorkflowID == "" || w.ID == tr.WorkflowID) {
			matches = append(matches, w.ID)
		}
	}
	if len(matches) != 1 {
		return core.Task{}, core.NotApplied(fmt.Errorf("expected one matching workflow for unified status %q; found %s (IDs: %s); use --ones-workflow to select one", tr.To, strconv.Itoa(len(matches)), strings.Join(matches, ", ")))
	}
	originalStatus := current.ProviderStatus
	// Re-read after workflow discovery to narrow the check-to-write interval.
	current, err = p.Get(ctx, tr.TaskID)
	if err != nil {
		return core.Task{}, err
	}
	if current.Version != tr.ExpectedVersion || current.Status != tr.From || current.ProviderStatus != originalStatus {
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
	completed, err := p.Get(ctx, tr.TaskID)
	if err != nil {
		return core.Task{}, fmt.Errorf("ONES task %q workflow executed but verification failed; reconcile before retrying: %w", tr.TaskID, err)
	}
	if completed.Status != tr.To {
		return core.Task{}, fmt.Errorf("ONES task %q workflow executed but status is %q, expected %q; reconcile before retrying", tr.TaskID, completed.Status, tr.To)
	}
	if tr.To == core.StatusDone && completed.ParentID != "" {
		if err := p.completeRequirementIfReady(ctx, completed.ParentID, completed.ID); err != nil {
			return core.Task{}, fmt.Errorf("ONES task %q completed, but checking or completing parent %q failed; inspect task and requirement, recover retained locks, then use provider task ones requirement reconcile --iteration %s --requirement %s: %w", completed.ID, completed.ParentID, completed.ProviderIterationID, completed.ParentID, err)
		}
	}
	return completed, nil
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
	task, err := p.Get(ctx, id)
	if err != nil {
		return false, err
	}
	return task.Status == core.StatusDone, nil
}
