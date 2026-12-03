package ones

import (
	"context"
	"encoding/json"
	"fmt"
)

// PlainDescription 从文本字段读取公共描述，不将远端 HTML 结构暴露给调用方。
func PlainDescription(ctx context.Context, root string, issue Issue) (string, error) {
	if issue.Description != "" || issue.RichDescription == "" {
		return issue.Description, nil
	}
	cfg, c, err := openClient(ctx, root)
	if err != nil {
		return "", err
	}
	key := issue.HumanReadableKey
	if key == "" {
		key = issue.DisplayID
	}
	if !issueIDPattern.MatchString(key) || !issueIDPattern.MatchString(cfg.ProjectID) {
		return "", fmt.Errorf("task description cannot be resolved")
	}
	if _, err = c.CallTool(ctx, "get_onesql_grammar_help", map[string]any{}); err != nil {
		return "", err
	}
	query := fmt.Sprintf("SELECT uuid, field001, field002 FROM issue WHERE v$cursor > '' AND field006 = '%s' AND field903 = '%s' LIMIT 1000, 50", cfg.ProjectID, key)
	raw, err := c.CallTool(ctx, "query_issues_by_onesql", map[string]any{"query": query})
	if err != nil {
		return "", err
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
		return "", fmt.Errorf("invalid description response")
	}
	row := result.Data.Rows[0]
	var id string
	if row.Type != "item" || json.Unmarshal(row.Item["uuid"], &id) != nil || id != issue.ID {
		return "", fmt.Errorf("description response does not match task")
	}
	value, ok := row.Item["field002"]
	if !ok {
		return "", fmt.Errorf("description field missing")
	}
	if string(value) == "null" {
		return "", nil
	}
	var text string
	if json.Unmarshal(value, &text) != nil {
		return "", fmt.Errorf("invalid description field")
	}
	return text, nil
}
