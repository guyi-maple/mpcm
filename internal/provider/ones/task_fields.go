package ones

import (
	"context"
	"encoding/json"
	"fmt"
)

type TaskFieldsSnapshot struct {
	Description string
	IterationID string
	ParentID    string
	Priority    *string
}

// ReadTaskFields 明确读取远端最新字段，避免把本地快照误认为远端状态。
func ReadTaskFields(ctx context.Context, root string, issue Issue) (TaskFieldsSnapshot, error) {
	var snapshot TaskFieldsSnapshot
	cfg, c, err := openClient(ctx, root)
	if err != nil {
		return snapshot, err
	}
	key := issue.HumanReadableKey
	if key == "" {
		key = issue.DisplayID
	}
	if !issueIDPattern.MatchString(key) || !issueIDPattern.MatchString(cfg.ProjectID) {
		return snapshot, fmt.Errorf("task fields cannot be resolved")
	}
	if _, err = c.CallTool(ctx, "get_onesql_grammar_help", map[string]any{}); err != nil {
		return snapshot, err
	}
	query := fmt.Sprintf("SELECT uuid, field001, field002, field011, field014, field012.name FROM issue WHERE v$cursor > '' AND field006 = '%s' AND field903 = '%s' LIMIT 1000, 50", cfg.ProjectID, key)
	raw, err := c.CallTool(ctx, "query_issues_by_onesql", map[string]any{"query": query})
	if err != nil {
		return snapshot, err
	}
	var result struct {
		Data *struct {
			Rows []struct {
				Type string                     `json:"type"`
				Item map[string]json.RawMessage `json:"item"`
			} `json:"data"`
			Page *struct {
				Next bool `json:"has_next_page"`
			} `json:"page_info"`
		} `json:"structuredContent"`
	}
	if json.Unmarshal(raw, &result) != nil || result.Data == nil || result.Data.Page == nil || result.Data.Page.Next || len(result.Data.Rows) != 1 {
		return snapshot, fmt.Errorf("invalid task fields response")
	}
	row := result.Data.Rows[0]
	var id string
	if row.Type != "item" || json.Unmarshal(row.Item["uuid"], &id) != nil || id != issue.ID {
		return snapshot, fmt.Errorf("task fields response does not match task")
	}
	for _, field := range []struct {
		key   string
		value *string
	}{{"field002", &snapshot.Description}, {"field011", &snapshot.IterationID}, {"field014", &snapshot.ParentID}} {
		value, ok := row.Item[field.key]
		if !ok {
			return snapshot, fmt.Errorf("task field missing")
		}
		if string(value) != "null" {
			if err = json.Unmarshal(value, field.value); err != nil {
				return snapshot, fmt.Errorf("invalid task field")
			}
		}
	}
	value, ok := row.Item["field012"]
	if !ok {
		return snapshot, fmt.Errorf("priority field missing")
	}
	if string(value) != "null" {
		var obj struct {
			Name string `json:"name"`
		}
		if json.Unmarshal(value, &obj) != nil {
			return snapshot, fmt.Errorf("invalid priority")
		}
		var priority string
		switch obj.Name {
		case "最高", "较高", "高":
			priority = "high"
		case "普通", "中":
			priority = "normal"
		case "较低", "最低", "低":
			priority = "low"
		}
		if priority != "" {
			snapshot.Priority = &priority
		}
	}
	return snapshot, nil
}
