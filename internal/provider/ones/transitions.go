package ones

import (
	"context"
	"fmt"
)

type transition struct {
	ID     string
	Status string
}

// availableTransitions 将供应商工作流转换为公共状态，ID 只在 provider 内部使用。
func availableTransitions(ctx context.Context, root, id string) ([]transition, error) {
	cfg, c, err := openClient(ctx, root)
	if err != nil {
		return nil, err
	}
	item, err := fetchIssueCurrent(ctx, cfg, c, id)
	if err != nil {
		return nil, err
	}
	raw, err := c.CallTool(ctx, "get_issue_executable_workflows", map[string]any{"issueID": id})
	if err != nil {
		return nil, err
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
		return nil, err
	}
	raw, err = c.CallTool(ctx, "get_issue_status", map[string]any{"projectID": cfg.ProjectID})
	if err != nil {
		return nil, err
	}
	var statuses struct {
		Data []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"data"`
	}
	if err = structured(raw, &statuses); err != nil {
		return nil, err
	}
	names := map[string]string{}
	for _, s := range statuses.Data {
		names[s.ID] = s.Name
	}
	result := []transition{}
	for _, f := range flows.Data {
		if f.Start != item.Issue.Status.ID {
			continue
		}
		name := names[f.End]
		status := NormalizedStatus(name)
		if status == "unknown" {
			status = NormalizedStatus(f.Name)
		}
		if status != "unknown" {
			result = append(result, transition{ID: f.ID, Status: status})
		}
	}
	return result, nil
}
func AvailableStatuses(ctx context.Context, root, id string) ([]string, error) {
	items, err := availableTransitions(ctx, root, id)
	if err != nil {
		return nil, err
	}
	result := []string{}
	seen := map[string]bool{}
	for _, t := range items {
		if !seen[t.Status] {
			seen[t.Status] = true
			result = append(result, t.Status)
		}
	}
	return result, nil
}
func TransitionToStatus(ctx context.Context, root, id, status string) (IssueView, error) {
	items, err := availableTransitions(ctx, root, id)
	if err != nil {
		return IssueView{}, err
	}
	chosen := ""
	for _, t := range items {
		if t.Status == status {
			if chosen != "" {
				return IssueView{}, fmt.Errorf("multiple transitions target %s", status)
			}
			chosen = t.ID
		}
	}
	if chosen == "" {
		return IssueView{}, fmt.Errorf("no transition to %s", status)
	}
	return TransitionByWorkflow(ctx, root, id, chosen)
}
