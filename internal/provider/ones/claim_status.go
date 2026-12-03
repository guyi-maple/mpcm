package ones

import (
	"context"
	"encoding/json"
	"fmt"
)

type StatusClaim struct {
	ID     string `json:"id"`
	Status string `json:"status"`
	Forced bool   `json:"forced"`
}

// ClaimByStatus 仅通过状态和 ONES 工作流领取，不写远端描述或租约。
func ClaimByStatus(ctx context.Context, root, id, workflow string, force bool) (StatusClaim, error) {
	cfg, c, err := openClient(ctx, root)
	if err != nil {
		return StatusClaim{}, err
	}
	view, err := fetchIssueCurrent(ctx, cfg, c, id)
	if err != nil {
		return StatusClaim{}, err
	}
	state := view.Issue.Status.Name
	if isInProgress(state) {
		if !force {
			return StatusClaim{}, fmt.Errorf("task is already in progress; use --force to claim")
		}
		identity, err := c.CallTool(ctx, "who_am_i", map[string]any{})
		if err != nil {
			return StatusClaim{}, err
		}
		userID, err := decodeCurrentUserID(identity)
		if err != nil {
			return StatusClaim{}, err
		}
		if view.Issue.Assignee.ID != userID {
			ack, e := c.CallTool(ctx, "update_issue", map[string]any{"issueID": id, "assignee": userID})
			if e != nil {
				return StatusClaim{}, fmt.Errorf("force claim outcome unknown; reread task: %w", e)
			}
			var result struct{}
			if e = structured(ack, &result); e != nil {
				return StatusClaim{}, fmt.Errorf("force claim outcome unknown; reread task: %w", e)
			}
			view, e = fetchIssueCurrent(ctx, cfg, c, id)
			if e != nil || view.Issue.Assignee.ID != userID {
				return StatusClaim{}, fmt.Errorf("force claim could not be verified")
			}
		}
		return StatusClaim{ID: id, Status: state, Forced: true}, nil
	}
	if state != "方案评审通过" && state != "待开始" {
		return StatusClaim{}, fmt.Errorf("task status %s cannot be claimed", NormalizedStatus(state))
	}
	raw, err := c.CallTool(ctx, "get_issue_executable_workflows", map[string]any{"issueID": id})
	if err != nil {
		return StatusClaim{}, err
	}
	var flows struct {
		Data []struct {
			ID    string `json:"id"`
			Start string `json:"start"`
			End   string `json:"end"`
			Name  string `json:"name"`
		} `json:"data"`
	}
	if err = structured(raw, &flows); err != nil {
		return StatusClaim{}, err
	}
	statusRaw, err := c.CallTool(ctx, "get_issue_status", map[string]any{"projectID": cfg.ProjectID})
	if err != nil {
		return StatusClaim{}, err
	}
	var statuses struct {
		Data []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"data"`
	}
	if err = structured(statusRaw, &statuses); err != nil {
		return StatusClaim{}, err
	}
	names := map[string]string{}
	for _, s := range statuses.Data {
		names[s.ID] = s.Name
	}
	target, chosen := "", ""
	for _, f := range flows.Data {
		if f.Start != view.Issue.Status.ID || (workflow != "" && f.ID != workflow) {
			continue
		}
		name := names[f.End]
		if !isInProgress(name) && !isInProgress(f.Name) {
			continue
		}
		if chosen != "" {
			return StatusClaim{}, fmt.Errorf("multiple transitions match the requested status")
		}
		chosen = f.ID
		target = f.End
	}
	if chosen == "" {
		return StatusClaim{}, fmt.Errorf("no executable workflow to an in-progress status")
	}
	ack, err := c.CallTool(ctx, "execute_issue_workflow", map[string]any{"issueID": id, "id": chosen})
	if err != nil {
		return StatusClaim{}, fmt.Errorf("claim outcome unknown; reread task before retrying: %w", err)
	}
	var response struct{}
	if err = structured(ack, &response); err != nil {
		return StatusClaim{}, fmt.Errorf("claim outcome unknown; reread task before retrying: %w", err)
	}
	updated, err := fetchIssueCurrent(ctx, cfg, c, id)
	if err != nil {
		return StatusClaim{}, fmt.Errorf("claim could not be verified: %w", err)
	}
	if updated.Issue.Status.ID != target {
		return StatusClaim{}, fmt.Errorf("claim status mismatch; reread task")
	}
	return StatusClaim{ID: id, Status: updated.Issue.Status.Name}, nil
}

// decodeCurrentUserID 读取 ONES 当前用户身份。
func decodeCurrentUserID(raw json.RawMessage) (string, error) {
	var response struct {
		Data struct {
			UUID string `json:"uuid"`
			ID   string `json:"id"`
			Data struct {
				ID string `json:"id"`
			} `json:"data"`
		} `json:"structuredContent"`
	}
	if err := json.Unmarshal(raw, &response); err != nil {
		return "", fmt.Errorf("无法确认当前 ONES 用户身份")
	}
	id := response.Data.UUID
	if id == "" {
		id = response.Data.ID
	}
	if id == "" {
		id = response.Data.Data.ID
	}
	if !issueIDPattern.MatchString(id) {
		return "", fmt.Errorf("无法确认当前 ONES 用户身份")
	}
	return id, nil
}

// isInProgress 匹配常见的 ONES 在研状态名称。
func isInProgress(name string) bool {
	switch name {
	case "开发中", "进行中", "正在开发中", "研发中":
		return true
	}
	return false
}

// TransitionByWorkflow 使用远端当前可执行工作流流转，不修改描述。
func TransitionByWorkflow(ctx context.Context, root, id, workflow string) (IssueView, error) {
	if workflow == "" {
		return IssueView{}, fmt.Errorf("workflow is required")
	}
	cfg, c, err := openClient(ctx, root)
	if err != nil {
		return IssueView{}, err
	}
	view, err := fetchIssueCurrent(ctx, cfg, c, id)
	if err != nil {
		return IssueView{}, err
	}
	raw, err := c.CallTool(ctx, "get_issue_executable_workflows", map[string]any{"issueID": id})
	if err != nil {
		return IssueView{}, err
	}
	var flows struct {
		Data []struct {
			ID    string `json:"id"`
			Start string `json:"start"`
			End   string `json:"end"`
		} `json:"data"`
	}
	if err = structured(raw, &flows); err != nil {
		return IssueView{}, err
	}
	target := ""
	for _, flow := range flows.Data {
		if flow.ID == workflow && flow.Start == view.Issue.Status.ID {
			target = flow.End
			break
		}
	}
	if target == "" {
		return IssueView{}, fmt.Errorf("workflow is not executable from current status")
	}
	raw, err = c.CallTool(ctx, "execute_issue_workflow", map[string]any{"issueID": id, "id": workflow})
	if err != nil {
		return IssueView{}, fmt.Errorf("transition result unknown; reread task: %w", err)
	}
	var ack struct{}
	if err = structured(raw, &ack); err != nil {
		return IssueView{}, fmt.Errorf("transition result unknown; reread task: %w", err)
	}
	updated, err := fetchIssueCurrent(ctx, cfg, c, id)
	if err != nil {
		return IssueView{}, err
	}
	if updated.Issue.Status.ID != target {
		return IssueView{}, fmt.Errorf("transition could not be verified")
	}
	return updated, nil
}
