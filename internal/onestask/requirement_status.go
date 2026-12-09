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
