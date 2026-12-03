package ones

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// ConfigureDependencyField 先核实项目字段类型，再持久化配置。
func ConfigureDependencyField(ctx context.Context, root, id string) (string, error) {
	if !issueIDPattern.MatchString(id) {
		return "", fmt.Errorf("invalid field ID")
	}
	cfg, c, err := openClient(ctx, root)
	if err != nil {
		return "", err
	}
	cursor := ""
	seen := map[string]bool{}
	name := ""
	for {
		args := map[string]any{"projectID": cfg.ProjectID}
		if cursor != "" {
			args["cursor"] = cursor
		}
		raw, e := c.CallTool(ctx, "get_issue_fields", args)
		if e != nil {
			return "", e
		}
		var response struct {
			Data struct {
				List []fieldChoice `json:"list"`
				Page struct {
					Next   bool   `json:"hasNextPage"`
					Cursor string `json:"endCursor"`
				} `json:"pageInfo"`
			} `json:"data"`
		}
		if e = structured(raw, &response); e != nil {
			return "", e
		}
		for _, f := range response.Data.List {
			if f.ID == id {
				if f.Kind != "multi_task_link" || f.Type != "multi_reference_object" {
					return "", fmt.Errorf("field is not a multi-task link")
				}
				name = f.Name
			}
		}
		if !response.Data.Page.Next {
			break
		}
		next := response.Data.Page.Cursor
		if n, e := strconv.Atoi(next); e == nil {
			next = strconv.Itoa(n + 1)
		}
		if next == "" || seen[next] {
			return "", fmt.Errorf("invalid field cursor")
		}
		seen[next] = true
		cursor = next
	}
	if name == "" {
		return "", fmt.Errorf("field not found in selected project")
	}
	// 通用“关联”在两端对称出现，无法推断哪一端是前置任务。
	if name == "关联" || name == "关联工作项" {
		return "", fmt.Errorf("field %s is a symmetric association and cannot identify dependency direction; select a directional predecessor field", name)
	}
	cfg.Fields.Dependencies = id
	b, err := yaml.Marshal(cfg)
	if err != nil {
		return "", err
	}
	f, err := os.CreateTemp(root, ".mpcm-provider-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(f.Name())
	if err = f.Chmod(0600); err != nil {
		f.Close()
		return "", err
	}
	if _, err = f.Write(b); err != nil {
		f.Close()
		return "", err
	}
	if err = f.Sync(); err != nil {
		f.Close()
		return "", err
	}
	if err = f.Close(); err != nil {
		return "", err
	}
	if err = os.Rename(f.Name(), filepath.Join(root, ConfigFile)); err != nil {
		return "", err
	}
	return name, nil
}

// queryDependencies 显式查询字段；只有明确返回 null 才代表空关联。
func queryDependencies(ctx context.Context, c *MCPClient, cfg Config, issue Issue) ([]string, error) {
	field := cfg.Fields.Dependencies
	key := issue.HumanReadableKey
	if key == "" {
		key = issue.DisplayID
	}
	if !issueIDPattern.MatchString(field) || !issueIDPattern.MatchString(cfg.ProjectID) || !issueIDPattern.MatchString(key) {
		return nil, fmt.Errorf("cannot query dependency field without valid project, field and issue key")
	}
	if _, err := c.CallTool(ctx, "get_onesql_grammar_help", map[string]any{}); err != nil {
		return nil, err
	}
	query := fmt.Sprintf("SELECT uuid, field001, %s FROM issue WHERE v$cursor > '' AND field006 = '%s' AND field903 = '%s' LIMIT 1000, 50", field, cfg.ProjectID, key)
	raw, err := c.CallTool(ctx, "query_issues_by_onesql", map[string]any{"query": query})
	if err != nil {
		return nil, err
	}
	var envelope struct {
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
	if err = json.Unmarshal(raw, &envelope); err != nil || envelope.Data == nil || envelope.Data.Page == nil || envelope.Data.Page.Next || len(envelope.Data.Rows) != 1 {
		return nil, fmt.Errorf("invalid dependency query response")
	}
	row := envelope.Data.Rows[0]
	var id string
	if row.Type != "item" || json.Unmarshal(row.Item["uuid"], &id) != nil || id != issue.ID {
		return nil, fmt.Errorf("dependency query returned wrong task")
	}
	value, ok := row.Item[field]
	if !ok {
		return nil, fmt.Errorf("dependency field missing from ONES query")
	}
	if strings.TrimSpace(string(value)) == "null" {
		return []string{}, nil
	}
	issue.FieldValues = []FieldValue{{ID: field, Value: value}}
	return dependencyIDs(issue, field)
}

func ReadIssueDependencies(ctx context.Context, root, id string) ([]string, error) {
	cfg, c, err := openClient(ctx, root)
	if err != nil {
		return nil, err
	}
	issue, err := fetchIssueCurrent(ctx, cfg, c, id)
	if err != nil {
		return nil, err
	}
	for _, f := range issue.Issue.FieldValues {
		if f.ID == cfg.Fields.Dependencies {
			return dependencyIDs(issue.Issue, cfg.Fields.Dependencies)
		}
	}
	return queryDependencies(ctx, c, cfg, issue.Issue)
}

func dependenciesWithClient(ctx context.Context, cfg Config, c *MCPClient, issue Issue) ([]string, error) {
	for _, field := range issue.FieldValues {
		if field.ID == cfg.Fields.Dependencies {
			return dependencyIDs(issue, cfg.Fields.Dependencies)
		}
	}
	return queryDependencies(ctx, c, cfg, issue)
}

// AddIssueDependency 保留既有定向依赖并检查循环；写入结果未知时禁止自动重试。
func AddIssueDependency(ctx context.Context, root, id, dependency string) ([]string, error) {
	if !issueIDPattern.MatchString(id) || !issueIDPattern.MatchString(dependency) || id == dependency {
		return nil, fmt.Errorf("invalid dependency")
	}
	cfg, c, err := openClient(ctx, root)
	if err != nil {
		return nil, err
	}
	if !issueIDPattern.MatchString(cfg.Fields.Dependencies) {
		return nil, fmt.Errorf("dependency field is not configured")
	}
	issue, err := fetchIssueCurrent(ctx, cfg, c, id)
	if err != nil {
		return nil, err
	}
	existing, err := dependenciesWithClient(ctx, cfg, c, issue.Issue)
	if err != nil {
		return nil, err
	}
	for _, v := range existing {
		if v == dependency {
			return existing, nil
		}
	}
	// 遍历前置链，拒绝把目标任务接回自身；上限防止意外扫描整个组织。
	visited := map[string]bool{}
	var visit func(string) error
	visit = func(current string) error {
		if current == id {
			return fmt.Errorf("dependency would create a cycle")
		}
		if visited[current] {
			return nil
		}
		if len(visited) >= 500 {
			return fmt.Errorf("dependency graph too large to validate")
		}
		visited[current] = true
		view, e := fetchIssueCurrent(ctx, cfg, c, current)
		if e != nil {
			return e
		}
		deps, e := dependenciesWithClient(ctx, cfg, c, view.Issue)
		if e != nil {
			return e
		}
		for _, d := range deps {
			if e = visit(d); e != nil {
				return e
			}
		}
		return nil
	}
	if err = visit(dependency); err != nil {
		return nil, err
	}
	// 写前复核，以免静默覆盖检查期间的变更；ONES 未提供原子 CAS。
	latest, err := fetchIssueCurrent(ctx, cfg, c, id)
	if err != nil {
		return nil, err
	}
	current, err := dependenciesWithClient(ctx, cfg, c, latest.Issue)
	if err != nil {
		return nil, err
	}
	if !sameIDs(existing, current) {
		return nil, fmt.Errorf("dependencies changed during validation; reread before retrying")
	}
	updated := append(append([]string{}, current...), dependency)
	raw, err := c.CallTool(ctx, "update_issue", map[string]any{"issueID": id, "fieldValues": []any{map[string]any{"fieldID": cfg.Fields.Dependencies, "value": updated}}})
	if err != nil {
		return nil, fmt.Errorf("dependency update outcome unknown; reread before retrying: %w", err)
	}
	var ack struct{}
	if err = structured(raw, &ack); err != nil {
		return nil, fmt.Errorf("dependency update outcome unknown; reread before retrying: %w", err)
	}
	confirmed, err := fetchIssueCurrent(ctx, cfg, c, id)
	if err != nil {
		return nil, fmt.Errorf("dependency update could not be verified: %w", err)
	}
	got, err := dependenciesWithClient(ctx, cfg, c, confirmed.Issue)
	if err != nil {
		return nil, err
	}
	if !sameIDs(updated, got) {
		return nil, fmt.Errorf("dependency update differs from expected; reread task")
	}
	return got, nil
}
func sameIDs(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	m := map[string]int{}
	for _, v := range a {
		m[v]++
	}
	for _, v := range b {
		m[v]--
	}
	for _, n := range m {
		if n != 0 {
			return false
		}
	}
	return true
}
