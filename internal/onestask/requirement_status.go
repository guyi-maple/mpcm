package onestask

import (
	"context"
	"fmt"
)

// setRequirementStatus 使用项目状态 ID 匹配工作流，并在执行前复查版本。
// ONES 没有暴露原子条件写入；外部并发变更仍需由服务端工作流拒绝。
func (p Provider) setRequirementStatus(ctx context.Context, id, target string) error {
	return p.setRequirementStatusFrom(ctx, id, target, "")
}
func (p Provider) setRequirementStatusFrom(ctx context.Context, id, target, expected string) error {
	read := func() (detail, error) {
		var r detailResult
		if err := p.Client.Call(ctx, "get_issue_details", map[string]any{"issueID": id}, &r); err != nil {
			return detail{}, err
		}
		if err := check(r.Result, r.Message); err != nil {
			return detail{}, err
		}
		if r.Data.ID != id || r.Data.Project.ID != p.ProjectID || r.Data.Status.ID == "" || r.Data.ServerUpdateStamp == "" {
			return detail{}, fmt.Errorf("incomplete or foreign ONES requirement %q", id)
		}
		return r.Data, nil
	}
	current, err := read()
	if err != nil {
		return err
	}
	typeID, err := p.issueTypeByName(ctx, "需求")
	if err != nil {
		return err
	}
	if current.IssueType.ID != typeID {
		return fmt.Errorf("ONES issue %q is not a requirement", id)
	}
	if expected != "" && current.Status.Name != expected && current.Status.Name != target {
		return fmt.Errorf("requirement %q status changed to %q", id, current.Status.Name)
	}
	targetID, err := p.requirementStatusID(ctx, target)
	if err != nil {
		return err
	}
	if current.Status.ID == targetID {
		return nil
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
	if err = p.Client.Call(ctx, "get_issue_executable_workflows", map[string]any{"issueID": id}, &workflows); err != nil {
		return err
	}
	if err = check(workflows.Result, workflows.Message); err != nil {
		return err
	}
	matches := []string{}
	for _, w := range workflows.Data {
		if w.Start == current.Status.ID && w.End == targetID && w.ID != "" {
			matches = append(matches, w.ID)
		}
	}
	if len(matches) != 1 {
		return fmt.Errorf("requirement %q: expected one workflow to %q; found %d", id, target, len(matches))
	}
	latest, err := read()
	if err != nil {
		return err
	}
	if latest.Status.ID != current.Status.ID || latest.ServerUpdateStamp != current.ServerUpdateStamp {
		return fmt.Errorf("requirement %q changed during workflow discovery", id)
	}
	var result struct {
		Result  string `json:"result"`
		Message string `json:"message"`
	}
	if err = p.Client.Call(ctx, "execute_issue_workflow", map[string]any{"issueID": id, "id": matches[0]}, &result); err != nil {
		return fmt.Errorf("requirement %q transition result unknown; reconcile before retrying: %w", id, err)
	}
	if err = check(result.Result, result.Message); err != nil {
		return err
	}
	latest, err = read()
	if err != nil {
		return fmt.Errorf("requirement %q transition executed but verification failed: %w", id, err)
	}
	if latest.Status.ID != targetID {
		return fmt.Errorf("requirement %q transition executed but status is %q, expected %q", id, latest.Status.ID, targetID)
	}
	return nil
}

func (p Provider) ApproveCarrierRequirement(ctx context.Context, id string) error {
	return p.transitionRequirement(ctx, id, p.workflowName("approved"))
}

// 复用已保存的承载需求时不能把已开始研发的需求回退到评审通过。
func (p Provider) CheckCarrierRequirement(ctx context.Context, id string) error {
	var r detailResult
	if err := p.Client.Call(ctx, "get_issue_details", map[string]any{"issueID": id}, &r); err != nil {
		return err
	}
	if err := check(r.Result, r.Message); err != nil {
		return err
	}
	typ, err := p.issueTypeByName(ctx, "需求")
	if err != nil {
		return err
	}
	if r.Data.ID != id || r.Data.Project.ID != p.ProjectID || r.Data.IssueType.ID != typ {
		return fmt.Errorf("invalid carrier requirement %q", id)
	}
	if r.Data.Status.Name != p.workflowName("approved") && r.Data.Status.Name != p.workflowName("development") {
		return fmt.Errorf("carrier requirement %q status %q requires reconciliation before reuse", id, r.Data.Status.Name)
	}
	return nil
}

// CheckClaimRequirement 读取远端父需求，而不依赖本地任务集合。
func (p Provider) CheckClaimRequirement(ctx context.Context, taskID string) (string, error) {
	task, err := p.Get(ctx, taskID)
	if err != nil {
		return "", err
	}
	if task.ParentID == "" {
		return "", fmt.Errorf("task %q has no parent requirement", taskID)
	}
	typ, err := p.issueTypeByName(ctx, "需求")
	if err != nil {
		return "", err
	}
	id := task.ParentID
	seen := map[string]bool{taskID: true}
	for id != "" {
		if seen[id] {
			return "", fmt.Errorf("cycle in ONES task hierarchy at %q", id)
		}
		seen[id] = true
		var r detailResult
		if err = p.Client.Call(ctx, "get_issue_details", map[string]any{"issueID": id}, &r); err != nil {
			return "", err
		}
		if err = check(r.Result, r.Message); err != nil {
			return "", err
		}
		if r.Data.ID != id || r.Data.Project.ID != p.ProjectID || r.Data.Status.ID == "" {
			return "", fmt.Errorf("invalid ONES ancestor %q", id)
		}
		if r.Data.IssueType.ID == typ {
			if r.Data.Status.Name != p.workflowName("approved") && r.Data.Status.Name != p.workflowName("development") {
				return "", fmt.Errorf("requirement %q status %q does not allow claiming", id, r.Data.Status.Name)
			}
			return id, nil
		}
		if r.Data.IssueType.ID != p.IssueTypeID {
			return "", fmt.Errorf("ancestor %q is neither a task nor a requirement", id)
		}
		id = r.Data.Parent.ID
	}
	return "", fmt.Errorf("task %q has no ancestor requirement", taskID)
}
func (p Provider) AfterClaimRequirement(ctx context.Context, taskID string) error {
	id, err := p.CheckClaimRequirement(ctx, taskID)
	if err != nil {
		return err
	}
	var r detailResult
	if err = p.Client.Call(ctx, "get_issue_details", map[string]any{"issueID": id}, &r); err != nil {
		return err
	}
	if err = check(r.Result, r.Message); err != nil {
		return err
	}
	if r.Data.ID != id {
		return fmt.Errorf("incomplete requirement %q", id)
	}
	if r.Data.Status.Name == p.workflowName("development") {
		return nil
	}
	if r.Data.Status.Name != p.workflowName("approved") {
		return fmt.Errorf("requirement %q status changed to %q", id, r.Data.Status.Name)
	}
	return p.transitionRequirementFrom(ctx, id, p.workflowName("development"), p.workflowName("approved"))
}

// requirementStatusID 拒绝缺失或重名的项目状态。
func (p Provider) requirementStatusID(ctx context.Context, target string) (string, error) {
	statuses, err := p.projectStatuses(ctx)
	if err != nil {
		return "", err
	}
	ids := []string{}
	for _, s := range statuses {
		if s.Name == target && s.ID != "" {
			ids = append(ids, s.ID)
		}
	}
	if len(ids) != 1 {
		return "", fmt.Errorf("expected one ONES status named %q; found %d", target, len(ids))
	}
	return ids[0], nil
}

// projectStatuses 一次读取项目状态，区分查询失败与状态缺失。
func (p Provider) projectStatuses(ctx context.Context) ([]struct {
	ID   string `json:"uuid"`
	Name string `json:"name"`
}, error) {
	var statuses struct {
		Result  string `json:"result"`
		Message string `json:"message"`
		Data    []struct {
			ID   string `json:"uuid"`
			Name string `json:"name"`
		} `json:"data"`
	}
	if err := p.Client.Call(ctx, "get_issue_status", map[string]any{"projectID": p.ProjectID}, &statuses); err != nil {
		return nil, err
	}
	if err := check(statuses.Result, statuses.Message); err != nil {
		return nil, err
	}
	return statuses.Data, nil
}
