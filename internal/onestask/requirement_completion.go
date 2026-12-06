package onestask

import (
	"context"
	"errors"
	"fmt"
	"mpcm/internal/core"
	"strings"
)

func (p Provider) IsExternalParent(ctx context.Context, id string) (bool, error) {
	var d detailResult
	if err := p.Client.Call(ctx, "get_issue_details", map[string]any{"issueID": id}, &d); err != nil {
		return false, err
	}
	if err := check(d.Result, d.Message); err != nil {
		return false, err
	}
	if d.Data.ID != id || d.Data.Project.ID != p.ProjectID || d.Data.IssueType.ID == "" {
		return false, fmt.Errorf("invalid ONES parent %q", id)
	}
	typ, err := p.issueTypeByName(ctx, "需求")
	if err != nil {
		return false, err
	}
	return d.Data.IssueType.ID == typ, nil
}

func (p Provider) ListDirectChildren(ctx context.Context, parent string) ([]core.Task, error) {
	var d detailResult
	if err := p.Client.Call(ctx, "get_issue_details", map[string]any{"issueID": parent}, &d); err != nil {
		return nil, err
	}
	if err := check(d.Result, d.Message); err != nil {
		return nil, err
	}
	if d.Data.ID != parent || d.Data.Project.ID != p.ProjectID || d.Data.IssueType.ID != p.IssueTypeID || d.Data.SubIssueCount == nil {
		return nil, fmt.Errorf("cannot verify ONES parent task %q or child count", parent)
	}
	ids, err := p.directSubtaskIDs(ctx, parent)
	if err != nil {
		return nil, err
	}
	if len(ids) != *d.Data.SubIssueCount {
		return nil, fmt.Errorf("ONES task %q reports %d children but query returned %d", parent, *d.Data.SubIssueCount, len(ids))
	}
	out := make([]core.Task, 0, len(ids))
	for _, id := range ids {
		task, err := p.Get(ctx, id)
		if err != nil {
			return nil, err
		}
		if task.ParentID != parent {
			return nil, fmt.Errorf("task %q parent changed", id)
		}
		out = append(out, task)
	}
	return out, nil
}

// directSubtaskIDs 查询所有直接一级子任务，不依赖本地迭代成员；过量或分页不完整时拒绝推进。
func (p Provider) directSubtaskIDs(ctx context.Context, parent string) ([]string, error) {
	if p.Client == nil || p.ProjectID == "" || p.IssueTypeID == "" || parent == "" {
		return nil, errors.New("ONES project, task type and parent are required")
	}
	for _, v := range []string{p.ProjectID, p.IssueTypeID, parent} {
		if strings.ContainsAny(v, "'\\") {
			return nil, errors.New("invalid ONES query identifier")
		}
	}
	if err := p.Client.Call(ctx, "get_onesql_grammar_help", map[string]any{}, nil); err != nil {
		return nil, err
	}
	ids := []string{}
	seen := map[string]bool{}
	cursors := map[string]bool{}
	cursor := ""
	total := -1
	for {
		if cursors[cursor] || strings.ContainsAny(cursor, "'\\") {
			return nil, errors.New("invalid or repeated ONES query cursor")
		}
		cursors[cursor] = true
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
				Total   *int   `json:"total_count"`
			} `json:"page_info"`
		}
		query := fmt.Sprintf("SELECT uuid, field001 FROM issue WHERE v$cursor > '%s' AND field007 = '%s' AND field014 = '%s' LIMIT 1000, 50", cursor, p.IssueTypeID, parent)
		if err := p.Client.Call(ctx, "query_issues_by_onesql", map[string]any{"query": query}, &r); err != nil {
			return nil, err
		}
		if err := check(r.Result, r.Message); err != nil {
			return nil, err
		}
		if r.PageInfo.Total == nil || *r.PageInfo.Total < 0 || *r.PageInfo.Total > 1000 {
			return nil, errors.New("ONES sibling query missing total or exceeds 1000 results; refusing incomplete completion check")
		}
		if total >= 0 && total != *r.PageInfo.Total {
			return nil, errors.New("ONES sibling count changed during pagination")
		}
		total = *r.PageInfo.Total
		for _, row := range r.Data {
			id := row.Item.UUID
			if id == "" || seen[id] {
				return nil, fmt.Errorf("invalid or duplicate ONES sibling ID %q", id)
			}
			seen[id] = true
			ids = append(ids, id)
		}
		if !r.PageInfo.HasNext {
			if len(ids) != total {
				return nil, fmt.Errorf("ONES sibling query returned %d of %d tasks", len(ids), total)
			}
			return ids, nil
		}
		if r.PageInfo.End == "" {
			return nil, errors.New("ONES sibling query missing cursor")
		}
		cursor = r.PageInfo.End
	}
}

// completeRequirementIfReady 只检查直接一级子任务，远端写入不可与外部变更原子化。
func (p Provider) completeRequirementIfReady(ctx context.Context, requirementID, completedTaskID string) error {
	var parent detailResult
	if err := p.Client.Call(ctx, "get_issue_details", map[string]any{"issueID": requirementID}, &parent); err != nil {
		return err
	}
	if err := check(parent.Result, parent.Message); err != nil {
		return err
	}
	if parent.Data.ID != requirementID || parent.Data.Project.ID != p.ProjectID || parent.Data.IssueType.ID == "" {
		return fmt.Errorf("invalid parent %q", requirementID)
	}
	typ, err := p.issueTypeByName(ctx, "需求")
	if err != nil {
		return err
	}
	if parent.Data.IssueType.ID != typ {
		return nil
	} // 上级是任务或其他类型时交由 CLI 层处理。
	ids, err := p.directSubtaskIDs(ctx, requirementID)
	if err != nil {
		return err
	}
	if len(ids) == 0 {
		return fmt.Errorf("requirement %q has no direct subtasks; cannot confirm completion", requirementID)
	}
	// ONES 可见性可能使查询结果少于父项记录的子项总数；宁可要求核对，也不能误判全部完成。
	if parent.Data.SubIssueCount == nil {
		return fmt.Errorf("requirement %q did not report its child count; cannot verify complete visibility", requirementID)
	}
	if *parent.Data.SubIssueCount != len(ids) {
		return fmt.Errorf("requirement %q reports %d children but query returned %d direct subtasks; reconcile visibility or other child types", requirementID, *parent.Data.SubIssueCount, len(ids))
	}
	found := completedTaskID == ""
	for _, id := range ids {
		if id == completedTaskID {
			found = true
		}
		task, err := p.Get(ctx, id)
		if err != nil {
			return fmt.Errorf("read sibling %q: %w", id, err)
		}
		if task.ParentID != requirementID {
			return fmt.Errorf("sibling %q parent changed; retry after reconciliation", id)
		}
		if task.Status != core.StatusDone {
			return nil
		}
	}
	if !found {
		return fmt.Errorf("completed task %q missing from requirement %q sibling query", completedTaskID, requirementID)
	}
	// 在写入父需求前重新核对直接子任务集合；ONES 不提供跨查询和流转的原子条件写入。
	latest, err := p.directSubtaskIDs(ctx, requirementID)
	if err != nil {
		return err
	}
	if len(latest) != len(ids) {
		return fmt.Errorf("requirement %q direct subtasks changed during completion check", requirementID)
	}
	seen := make(map[string]bool, len(ids))
	for _, id := range ids {
		seen[id] = true
	}
	for _, id := range latest {
		if !seen[id] {
			return fmt.Errorf("requirement %q direct subtasks changed during completion check", requirementID)
		}
	}
	return p.transitionRequirementFrom(ctx, requirementID, p.workflowName("development_done"), p.workflowName("development"))
}
