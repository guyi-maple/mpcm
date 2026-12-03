package ones

import (
	"context"
	"fmt"
)

// AdvanceRequirement 对需求逐步执行方案流转；不修改工作项描述。
func AdvanceRequirement(ctx context.Context, root, id string) error {
	cfg, c, err := openClient(ctx, root)
	if err != nil {
		return err
	}
	view, err := fetchIssueCurrent(ctx, cfg, c, id)
	if err != nil {
		return err
	}
	if view.Issue.IssueType.Name == "" {
		return fmt.Errorf("cannot identify ONES issue type")
	}
	if view.Issue.IssueType.Name != "需求" {
		return nil
	}
	if view.Issue.Status.Name == "方案评审通过" {
		return nil
	}
	if view.Issue.Status.Name != "待规划" && view.Issue.Status.Name != "方案设计中" {
		return nil
	}
	statusRaw, err := c.CallTool(ctx, "get_issue_status", map[string]any{"projectID": cfg.ProjectID})
	if err != nil {
		return err
	}
	var statusList struct {
		Data []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"data"`
	}
	if err = structured(statusRaw, &statusList); err != nil {
		return err
	}
	statusNames := map[string]string{}
	for _, status := range statusList.Data {
		statusNames[status.ID] = status.Name
	}
	for _, targetName := range []string{"方案设计中", "方案评审通过"} {
		if view.Issue.Status.Name == targetName {
			continue
		}
		if view.Issue.Status.Name == "方案评审通过" {
			return nil
		}
		raw, e := c.CallTool(ctx, "get_issue_executable_workflows", map[string]any{"issueID": id})
		if e != nil {
			return e
		}
		var flows struct {
			Data []struct {
				ID    string `json:"id"`
				Start string `json:"start"`
				End   string `json:"end"`
				Name  string `json:"name"`
			} `json:"data"`
		}
		if e = structured(raw, &flows); e != nil {
			return e
		}
		chosen, target := "", ""
		for _, flow := range flows.Data {
			if flow.Start == view.Issue.Status.ID && (statusNames[flow.End] == targetName || flow.Name == targetName) {
				if chosen != "" {
					return fmt.Errorf("multiple workflows to %s", targetName)
				}
				chosen = flow.ID
				target = flow.End
			}
		}
		if chosen == "" {
			return fmt.Errorf("no executable workflow to %s from %s", targetName, view.Issue.Status.Name)
		}
		ack, e := c.CallTool(ctx, "execute_issue_workflow", map[string]any{"issueID": id, "id": chosen})
		if e != nil {
			return fmt.Errorf("workflow result unknown for %s; reread task: %w", targetName, e)
		}
		var result struct{}
		if e = structured(ack, &result); e != nil {
			return fmt.Errorf("workflow result unknown for %s; reread task: %w", targetName, e)
		}
		view, e = fetchIssueCurrent(ctx, cfg, c, id)
		if e != nil {
			return fmt.Errorf("workflow verification failed: %w", e)
		}
		if view.Issue.Status.ID != target || view.Issue.Status.Name != targetName {
			return fmt.Errorf("workflow target mismatch; reread task")
		}
	}
	return nil
}
