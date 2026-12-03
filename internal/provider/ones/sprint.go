package ones

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
)

// SearchSprints 将搜索限制在已选择的项目，避免关联其他项目的迭代。
func SearchSprints(ctx context.Context, root, query string) (json.RawMessage, error) {
	cfg, client, err := openClient(ctx, root)
	if err != nil {
		return nil, err
	}
	args := map[string]any{"projectID": cfg.ProjectID}
	if query != "" {
		args["input"] = query
	}
	return client.CallTool(ctx, "search_for_sprints", args)
}

// SprintDetails 由服务端按项目和迭代 ID 验证关联目标。
func SprintDetails(ctx context.Context, root, id string) (string, error) {
	if !issueIDPattern.MatchString(id) {
		return "", fmt.Errorf("invalid ONES iteration ID")
	}
	cfg, client, err := openClient(ctx, root)
	if err != nil {
		return "", err
	}
	raw, err := client.CallTool(ctx, "get_sprint_details", map[string]any{"projectID": cfg.ProjectID, "sprintID": id})
	if err != nil {
		return "", err
	}
	var result struct {
		Data json.RawMessage `json:"data"`
	}
	if err = structured(raw, &result); err != nil {
		return "", err
	}
	if len(result.Data) == 0 || string(result.Data) == "null" {
		return "", fmt.Errorf("ONES iteration not found")
	}
	return cfg.ProjectID, nil
}

var cursorPattern = regexp.MustCompile(`^[A-Za-z0-9+/=_-]+$`)

// SprintTask 是 ONESQL 返回的原始层级；不擅自压平远端父子关系。
type SprintTask struct {
	ID                string   `json:"uuid"`
	Title             string   `json:"field001"`
	Description       string   `json:"field002"`
	ParentID          string   `json:"field014"`
	StatusID          string   `json:"field005"`
	Dependencies      []string `json:"dependencies,omitempty" yaml:"dependencies,omitempty"`
	DependenciesKnown bool     `json:"-" yaml:"dependenciesKnown,omitempty"`
}

// SprintTasks 在同一 MCP 会话中读取语法和全部分页，拒绝循环或异常游标。
func SprintTasks(ctx context.Context, root, sprintID string) ([]SprintTask, error) {
	if !issueIDPattern.MatchString(sprintID) {
		return nil, fmt.Errorf("invalid ONES iteration ID")
	}
	cfg, c, err := openClient(ctx, root)
	if err != nil {
		return nil, err
	}
	if !issueIDPattern.MatchString(cfg.ProjectID) {
		return nil, fmt.Errorf("invalid ONES project ID")
	}
	if _, err = c.CallTool(ctx, "get_onesql_grammar_help", map[string]any{}); err != nil {
		return nil, err
	}
	if cfg.Fields.Dependencies != "" && !issueIDPattern.MatchString(cfg.Fields.Dependencies) {
		return nil, fmt.Errorf("invalid configured dependency field")
	}
	var result []SprintTask
	seen := map[string]bool{}
	cursor := ""
	for {
		fields := "uuid, field001, field002, field014, field005"
		if cfg.Fields.Dependencies != "" {
			fields += ", " + cfg.Fields.Dependencies
		}
		q := fmt.Sprintf("SELECT %s FROM issue WHERE v$cursor > '%s' AND field006 = '%s' AND field011 = '%s' LIMIT 1000, 50", fields, cursor, cfg.ProjectID, sprintID)
		raw, e := c.CallTool(ctx, "query_issues_by_onesql", map[string]any{"query": q})
		if e != nil {
			return nil, e
		}
		var envelope struct {
			Data *struct {
				Data []struct {
					Type string          `json:"type"`
					Item json.RawMessage `json:"item"`
				} `json:"data"`
				Page *struct {
					HasNext bool   `json:"has_next_page"`
					End     string `json:"end_cursor"`
				} `json:"page_info"`
			} `json:"structuredContent"`
		}
		if e = json.Unmarshal(raw, &envelope); e != nil {
			return nil, e
		}
		if envelope.Data == nil || envelope.Data.Data == nil || envelope.Data.Page == nil {
			return nil, fmt.Errorf("invalid ONES task page")
		}
		for _, row := range envelope.Data.Data {
			var item SprintTask
			var values map[string]json.RawMessage
			if row.Type != "item" || json.Unmarshal(row.Item, &item) != nil || json.Unmarshal(row.Item, &values) != nil || !issueIDPattern.MatchString(item.ID) || item.Title == "" {
				return nil, fmt.Errorf("invalid ONES task response")
			}
			if cfg.Fields.Dependencies != "" {
				value, ok := values[cfg.Fields.Dependencies]
				if !ok {
					return nil, fmt.Errorf("dependency field missing for task %s", item.ID)
				}
				item.DependenciesKnown = true
				if string(value) == "null" {
					item.Dependencies = []string{}
				} else {
					issue := Issue{ID: item.ID, FieldValues: []FieldValue{{ID: cfg.Fields.Dependencies, Value: value}}}
					var e error
					item.Dependencies, e = dependencyIDs(issue, cfg.Fields.Dependencies)
					if e != nil {
						return nil, e
					}
				}
			}
			result = append(result, item)
		}
		if !envelope.Data.Page.HasNext {
			break
		}
		next := envelope.Data.Page.End
		if next == "" || seen[next] || !cursorPattern.MatchString(next) {
			return nil, fmt.Errorf("invalid ONES pagination cursor")
		}
		seen[next] = true
		cursor = next
	}
	return result, nil
}

// ListSprints 解码成功响应，并保留服务端最多 50 条的限制。
func ListSprints(ctx context.Context, root string) (json.RawMessage, error) {
	raw, err := SearchSprints(ctx, root, "")
	if err != nil {
		return nil, err
	}
	var response struct {
		Data struct {
			List json.RawMessage `json:"list"`
		} `json:"data"`
	}
	if err = structured(raw, &response); err != nil {
		return nil, err
	}
	if len(response.Data.List) == 0 || string(response.Data.List) == "null" {
		return nil, fmt.Errorf("invalid iteration list response")
	}
	return response.Data.List, nil
}
