package ones

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// CreateSprint 不自动重试非幂等写入；出现网络错误时调用方需先查询确认。
func CreateSprint(ctx context.Context, root, name, start, end string) (json.RawMessage, error) {
	cfg, c, err := openClient(ctx, root)
	if err != nil {
		return nil, err
	}
	who, err := c.CallTool(ctx, "who_am_i", map[string]any{})
	if err != nil {
		return nil, err
	}
	var result struct {
		User struct {
			ID string `json:"uuid"`
		} `json:"structuredContent"`
	}
	if err = json.Unmarshal(who, &result); err != nil || result.User.ID == "" {
		return nil, fmt.Errorf("cannot determine ONES user")
	}
	args := map[string]any{"projectID": cfg.ProjectID, "ownerID": result.User.ID, "name": name, "startDate": start}
	if end != "" {
		args["endDate"] = end
	}
	raw, err := c.CallTool(ctx, "create_sprint", args)
	if err != nil {
		return nil, fmt.Errorf("iteration creation result unknown; search before retrying: %w", err)
	}
	var checked struct {
		Data json.RawMessage `json:"data"`
	}
	if err = structured(raw, &checked); err != nil {
		return nil, fmt.Errorf("iteration creation failed or result unknown; search before retrying: %w", err)
	}
	return checked.Data, nil
}

// CreateIssue 依据父任务决定需求或子任务类型，遵循项目实际工作项类型。
func CreateIssue(ctx context.Context, root, sprint, title, description, parent string) (json.RawMessage, error) {
	if !issueIDPattern.MatchString(sprint) || strings.TrimSpace(title) == "" || (parent != "" && !issueIDPattern.MatchString(parent)) {
		return nil, fmt.Errorf("invalid iteration, title, or parent")
	}
	cfg, c, err := openClient(ctx, root)
	if err != nil {
		return nil, err
	}
	want := "需求"
	if parent != "" {
		want = "子任务"
	}
	cursor := ""
	seen := map[string]bool{}
	typeID := ""
	for {
		args := map[string]any{"projectID": cfg.ProjectID}
		if cursor != "" {
			args["cursor"] = cursor
		}
		raw, e := c.CallTool(ctx, "get_issue_types", args)
		if e != nil {
			return nil, e
		}
		var result struct {
			Data struct {
				Types []struct {
					ID   string `json:"id"`
					Name string `json:"name"`
				} `json:"issueTypes"`
				Page struct {
					Next bool   `json:"hasNextPage"`
					End  string `json:"endCursor"`
				} `json:"pageInfo"`
			} `json:"structuredContent"`
		}
		if json.Unmarshal(raw, &result) != nil || result.Data.Types == nil {
			return nil, fmt.Errorf("invalid ONES issue types")
		}
		for _, t := range result.Data.Types {
			if t.Name == want {
				if typeID != "" {
					return nil, fmt.Errorf("multiple ONES issue types named %s", want)
				}
				typeID = t.ID
			}
		}
		if !result.Data.Page.Next {
			break
		}
		next := result.Data.Page.End
		if next == "" || seen[next] {
			return nil, fmt.Errorf("invalid issue types cursor")
		}
		seen[next] = true
		if n, e := strconv.Atoi(next); e == nil {
			next = strconv.Itoa(n + 1)
		}
		cursor = next
	}
	if typeID == "" {
		return nil, fmt.Errorf("ONES issue type %s not available in project", want)
	}
	fields := []any{map[string]any{"fieldID": "field011", "value": sprint}}
	if description != "" {
		fields = append(fields, map[string]any{"fieldID": "field002", "value": description})
	}
	args := map[string]any{"projectID": cfg.ProjectID, "issueTypeID": typeID, "title": title, "fieldValues": fields}
	if parent != "" {
		args["parentID"] = parent
	}
	raw, err := c.CallTool(ctx, "create_new_issue", args)
	if err != nil {
		return nil, fmt.Errorf("task creation result unknown; search before retrying: %w", err)
	}
	var result struct {
		Data json.RawMessage `json:"data"`
	}
	var created struct {
		ID string `json:"id"`
	}
	if err = structured(raw, &result); err != nil || json.Unmarshal(result.Data, &created) != nil || created.ID == "" {
		return nil, fmt.Errorf("task creation failed or result unknown; search before retrying")
	}
	return result.Data, nil
}
