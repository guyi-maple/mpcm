package onestask

import (
	"context"
	"errors"
	"fmt"
	"mpcm/internal/core"
	"strconv"
	"strings"
)

// issueTypeByName 在已连接项目内精确查找类型并检查分页，避免选择同名类型。
func (p Provider) issueTypeByName(ctx context.Context, name string) (string, error) {
	cursor := ""
	seen := map[string]bool{}
	var matches []namedID
	for {
		if seen[cursor] {
			return "", errors.New("repeated ONES issue type cursor")
		}
		seen[cursor] = true
		var r struct {
			Result     string `json:"result"`
			Message    string `json:"message"`
			IssueTypes []struct {
				ID   string `json:"id"`
				Name string `json:"name"`
			} `json:"issueTypes"`
			PageInfo struct {
				HasNext   bool   `json:"hasNextPage"`
				EndCursor string `json:"endCursor"`
			} `json:"pageInfo"`
		}
		args := map[string]any{"projectID": p.ProjectID}
		if cursor != "" {
			args["cursor"] = cursor
		}
		if err := p.Client.Call(ctx, "get_issue_types", args, &r); err != nil {
			return "", err
		}
		if err := check(r.Result, r.Message); err != nil {
			return "", err
		}
		for _, it := range r.IssueTypes {
			if it.Name == name {
				matches = append(matches, namedID{ID: it.ID, Name: it.Name})
			}
		}
		if !r.PageInfo.HasNext {
			break
		}
		cursor = r.PageInfo.EndCursor
		if cursor == "" {
			return "", errors.New("missing ONES issue type cursor")
		}
		if n, err := strconv.ParseUint(cursor, 10, 64); err == nil {
			if n == ^uint64(0) {
				return "", errors.New("ONES cursor overflow")
			}
			cursor = strconv.FormatUint(n+1, 10)
		}
	}
	return selectNamed("issue type", name, "--issue-type", matches)
}

// issueIDsInIteration 只查询选定项目、迭代和工作项类型；超出接口上限时拒绝部分结果。
func (p Provider) issueIDsInIteration(ctx context.Context, iterationID, typeID string) ([]string, error) {
	if p.Client == nil || p.ProjectID == "" || iterationID == "" || typeID == "" {
		return nil, errors.New("ONES project, iteration and issue type required")
	}
	for _, v := range []string{p.ProjectID, iterationID, typeID} {
		if strings.ContainsAny(v, "'\\") {
			return nil, errors.New("invalid ONES query identifier")
		}
	}
	if err := p.Client.Call(ctx, "get_onesql_grammar_help", map[string]any{}, nil); err != nil {
		return nil, err
	}
	result := []string{}
	cursor := ""
	seen := map[string]bool{}
	ids := map[string]bool{}
	for {
		if seen[cursor] {
			return nil, errors.New("ONES pagination cursor repeated")
		}
		seen[cursor] = true
		if strings.ContainsAny(cursor, "'\\") {
			return nil, errors.New("invalid ONES cursor")
		}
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
				Total   int    `json:"total_count"`
			} `json:"page_info"`
		}
		q := fmt.Sprintf("SELECT uuid, field001 FROM issue WHERE v$cursor > '%s' AND field006 = '%s' AND field011 = '%s' AND field007 = '%s' LIMIT 1000, 50", cursor, p.ProjectID, iterationID, typeID)
		if err := p.Client.Call(ctx, "query_issues_by_onesql", map[string]any{"query": q}, &r); err != nil {
			return nil, err
		}
		if err := check(r.Result, r.Message); err != nil {
			return nil, err
		}
		if r.PageInfo.Total > 1000 {
			return nil, errors.New("ONES iteration query exceeds 1000 results; refusing incomplete synchronization")
		}
		for _, row := range r.Data {
			id := row.Item.UUID
			if id == "" || ids[id] {
				return nil, fmt.Errorf("invalid or duplicate ONES issue ID %q", id)
			}
			ids[id] = true
			result = append(result, id)
		}
		if !r.PageInfo.HasNext {
			return result, nil
		}
		if r.PageInfo.End == "" {
			return nil, errors.New("ONES missing pagination cursor")
		}
		cursor = r.PageInfo.End
	}
}
func (p Provider) ValidateTaskType(ctx context.Context) error {
	id, err := p.issueTypeByName(ctx, "子任务")
	if err != nil {
		return err
	}
	if id != p.IssueTypeID {
		return fmt.Errorf("ONES task provider must use issue type 子任务 (%s); reconnect with --issue-type %s", id, id)
	}
	return nil
}
func (p Provider) ListInIteration(ctx context.Context, it core.ProviderIteration) ([]core.Task, error) {
	if err := p.ValidateTaskType(ctx); err != nil {
		return nil, err
	}
	ids, err := p.issueIDsInIteration(ctx, it.ID, p.IssueTypeID)
	if err != nil {
		return nil, err
	}
	tasks := make([]core.Task, 0, len(ids))
	for _, id := range ids {
		task, err := p.Get(ctx, id)
		if err != nil {
			return nil, fmt.Errorf("read ONES task %q: %w", id, err)
		}
		tasks = append(tasks, task)
	}
	return tasks, nil
}

// Requirement 描述 ONES 需求，独立于 CLI 任务状态协议。
type Requirement struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Description string `json:"description"`
}

func (p Provider) ListRequirements(ctx context.Context, it core.ProviderIteration) ([]Requirement, error) {
	id, err := p.issueTypeByName(ctx, "需求")
	if err != nil {
		return nil, err
	}
	ids, err := p.issueIDsInIteration(ctx, it.ID, id)
	if err != nil {
		return nil, err
	}
	out := make([]Requirement, 0, len(ids))
	for _, issueID := range ids {
		var d detailResult
		if err = p.Client.Call(ctx, "get_issue_details", map[string]any{"issueID": issueID}, &d); err != nil {
			return nil, err
		}
		if err = check(d.Result, d.Message); err != nil {
			return nil, err
		}
		if d.Data.ID != issueID {
			return nil, fmt.Errorf("ONES returned incomplete requirement %q", issueID)
		}
		description := d.Data.Description
		if description == "" {
			description = d.Data.DescriptionText
		}
		out = append(out, Requirement{ID: issueID, Title: d.Data.Title, Description: description})
	}
	return out, nil
}
func (p Provider) CreateCarrierRequirement(ctx context.Context, it core.ProviderIteration, name string) (string, error) {
	if err := p.ValidateTaskType(ctx); err != nil {
		return "", core.NotApplied(err)
	}
	typeID, err := p.issueTypeByName(ctx, "需求")
	if err != nil {
		return "", core.NotApplied(err)
	}
	args := map[string]any{"projectID": p.ProjectID, "issueTypeID": typeID, "title": "MPCM: " + name, "fieldValues": []map[string]any{{"fieldID": "field011", "value": it.ID}}}
	var r struct {
		Result  string `json:"result"`
		Message string `json:"message"`
		Data    struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err = p.Client.Call(ctx, "create_new_issue", args, &r); err != nil {
		return "", err
	}
	if err = check(r.Result, r.Message); err != nil {
		return "", core.NotApplied(err)
	}
	if r.Data.ID == "" {
		return "", errors.New("ONES carrier creation returned no ID; reconcile before retrying")
	}
	var detail detailResult
	if err = p.Client.Call(ctx, "get_issue_details", map[string]any{"issueID": r.Data.ID}, &detail); err != nil {
		return "", fmt.Errorf("ONES carrier requirement %q created but verification failed; reconcile before retrying: %w", r.Data.ID, err)
	}
	if err = check(detail.Result, detail.Message); err != nil {
		return "", fmt.Errorf("ONES carrier requirement %q created but verification failed; reconcile before retrying: %w", r.Data.ID, err)
	}
	if detail.Data.ID != r.Data.ID || detail.Data.Project.ID != p.ProjectID || detail.Data.IssueType.ID != typeID || detail.Data.Sprint.ID != it.ID {
		return "", fmt.Errorf("ONES carrier requirement %q created with unexpected project, type or iteration; reconcile before retrying", r.Data.ID)
	}
	return r.Data.ID, nil
}
