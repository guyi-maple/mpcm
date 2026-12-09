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

func (Provider) Hierarchy() core.TaskHierarchy { return core.TaskHierarchy{Known: true, MaxDepth: 2} }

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
	kind := core.TaskSubtask
	if r.Data.IssueType.ID != p.IssueTypeID {
		requirementID, e := p.issueTypeByName(ctx, "需求")
		if e != nil {
			return core.Task{}, e
		}
		if r.Data.IssueType.ID != requirementID {
			return core.Task{}, fmt.Errorf("ONES issue %q has unsupported type %q", id, r.Data.IssueType.ID)
		}
		kind = core.TaskRequirement
	}
	status, err := p.mapStatus(r.Data.Status.ID, r.Data.Status.Category)
	if kind == core.TaskRequirement {
		switch r.Data.Status.Name {
		case p.workflowName("planning"), p.workflowName("design"), p.workflowName("approved"):
			status, err = core.StatusTodo, nil
		case p.workflowName("development"):
			status, err = core.StatusDoing, nil
		case p.workflowName("development_done"):
			status, err = core.StatusDone, nil
		}
	}
	if err != nil {
		return core.Task{}, err
	}
	parentID := r.Data.Parent.ID
	if kind == core.TaskRequirement {
		parentID = ""
	}
	description := r.Data.Description
	if description == "" {
		description = r.Data.DescriptionText
	}
	return core.Task{Type: kind, ID: r.Data.ID, ParentID: parentID, Title: r.Data.Title, Description: description, Status: status, Version: r.Data.ServerUpdateStamp.String()}, nil
}

// 显式映射优先；ONES 自带的状态分类可作为读取状态的默认映射。
func (p Provider) mapStatus(id, category string) (core.TaskStatus, error) {
	if status, ok := p.StatusMap[id]; ok {
		if core.ValidTaskStatus(core.TaskStatus(status)) {
			return core.TaskStatus(status), nil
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
	typeID := p.IssueTypeID
	if t.Type == core.TaskRequirement {
		var e error
		typeID, e = p.issueTypeByName(ctx, "需求")
		if e != nil {
			return core.Task{}, core.NotApplied(e)
		}
	}
	args := map[string]any{"projectID": p.ProjectID, "issueTypeID": typeID, "title": t.Title}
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
	var persisted detailResult
	if err := p.Client.Call(ctx, "get_issue_details", map[string]any{"issueID": r.Data.ID}, &persisted); err != nil {
		return core.Task{}, fmt.Errorf("ONES task %q created but iteration verification failed: %w", r.Data.ID, err)
	}
	if err := check(persisted.Result, persisted.Message); err != nil {
		return core.Task{}, fmt.Errorf("ONES task %q created but iteration verification failed: %w", r.Data.ID, err)
	}
	if persisted.Data.ID != r.Data.ID || persisted.Data.Sprint.ID != iteration.ID {
		return core.Task{}, fmt.Errorf("ONES task %q created with unexpected iteration; reconcile", r.Data.ID)
	}
	if created.ParentID != t.ParentID {
		return core.Task{}, fmt.Errorf("ONES task %q created but parent is %q instead of %q; reconcile before retrying", r.Data.ID, created.ParentID, t.ParentID)
	}
	return created, nil
}
func (p Provider) UpdateStatus(ctx context.Context, tr core.Transition) (core.Task, error) {
	current, err := p.Get(ctx, tr.TaskID)
	if err != nil {
		return core.Task{}, core.NotApplied(err)
	}
	if !core.ValidTaskStatus(tr.From) || !core.ValidTaskStatus(tr.To) || tr.From == tr.To {
		return core.Task{}, core.NotApplied(errors.New("invalid unified status transition"))
	}
	if current.Version != tr.ExpectedVersion || current.Status != tr.From {
		return core.Task{}, core.NotApplied(errors.New("version or status conflict"))
	}
	if current.Type == core.TaskRequirement {
		target := ""
		switch tr.To {
		case core.StatusDoing:
			target = p.workflowName("development")
		case core.StatusDone:
			target = p.workflowName("development_done")
		default:
			return core.Task{}, core.NotApplied(errors.New("unsupported requirement transition"))
		}
		if err := p.transitionRequirement(ctx, tr.TaskID, target); err != nil {
			return core.Task{}, fmt.Errorf("ONES requirement transition failed; reconcile before retrying: %w", err)
		}
		updated, err := p.Get(ctx, tr.TaskID)
		if err != nil {
			return core.Task{}, fmt.Errorf("ONES requirement transitioned but verification failed: %w", err)
		}
		if updated.Status != tr.To {
			return core.Task{}, errors.New("ONES requirement transitioned to unexpected status; reconcile")
		}
		return updated, nil
	}
	var original detailResult
	if err := p.Client.Call(ctx, "get_issue_details", map[string]any{"issueID": tr.TaskID}, &original); err != nil {
		return core.Task{}, core.NotApplied(err)
	}
	if err := check(original.Result, original.Message); err != nil {
		return core.Task{}, core.NotApplied(err)
	}
	if original.Data.ID != tr.TaskID || original.Data.Status.ID == "" || original.Data.ServerUpdateStamp.String() != current.Version {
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
		return core.Task{}, core.NotApplied(err)
	}
	if err = check(workflows.Result, workflows.Message); err != nil {
		return core.Task{}, core.NotApplied(err)
	}
	matches := []string{}
	for _, w := range workflows.Data {
		if w.Start != original.Data.Status.ID {
			continue
		}
		target, ok := p.StatusMap[w.End]
		if !ok || !core.ValidTaskStatus(core.TaskStatus(target)) {
			return core.Task{}, core.NotApplied(fmt.Errorf("unmapped ONES workflow target %q; reconnect with --status-map %s=todo|doing|done", w.End, w.End))
		}
		if core.TaskStatus(target) == tr.To && (p.Workflow.Transitions[string(tr.To)] == "" || w.ID == p.Workflow.Transitions[string(tr.To)]) {
			matches = append(matches, w.ID)
		}
	}
	if len(matches) != 1 {
		return core.Task{}, core.NotApplied(fmt.Errorf("expected one matching workflow for unified status %q; found %s (IDs: %s); configure provider task ones workflow set-transition to select one", tr.To, strconv.Itoa(len(matches)), strings.Join(matches, ", ")))
	}
	originalStatus := original.Data.Status.ID
	// Re-read after workflow discovery to narrow the check-to-write interval.
	current, err = p.Get(ctx, tr.TaskID)
	if err != nil {
		return core.Task{}, core.NotApplied(err)
	}
	if current.Version != tr.ExpectedVersion || current.Status != tr.From {
		return core.Task{}, core.NotApplied(errors.New("version or status conflict"))
	}
	var latest detailResult
	if err := p.Client.Call(ctx, "get_issue_details", map[string]any{"issueID": tr.TaskID}, &latest); err != nil {
		return core.Task{}, core.NotApplied(err)
	}
	if err := check(latest.Result, latest.Message); err != nil {
		return core.Task{}, core.NotApplied(err)
	}
	if latest.Data.ID != tr.TaskID || latest.Data.Status.ID != originalStatus || latest.Data.ServerUpdateStamp.String() != current.Version {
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
