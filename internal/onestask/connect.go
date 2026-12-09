package onestask

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"mpcm/internal/core"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// Connect verifies read-only project metadata before returning settings.
type statusMappings map[string]string

func (m statusMappings) String() string { return "ID=todo|doing|done" }
func (m statusMappings) Set(value string) error {
	id, status, ok := strings.Cut(value, "=")
	if !ok || strings.TrimSpace(id) == "" || !core.ValidTaskStatus(core.TaskStatus(status)) {
		return errors.New("--status-map requires ID=todo|doing|done")
	}
	if old, exists := m[id]; exists && old != status {
		return errors.New("conflicting status mapping")
	}
	m[id] = status
	return nil
}

func Connect(ctx context.Context, args []string, in io.Reader, out io.Writer) (map[string]string, error) {
	return connect(ctx, args, in, out, func(endpoint, tokenPath string) Client { return HTTPClient{URL: endpoint, TokenFile: tokenPath} })
}

// 注入客户端使名称解析可使用真实协议形状的测试替身，无需网络。
func connect(ctx context.Context, args []string, in io.Reader, out io.Writer, clientFactory func(string, string) Client) (map[string]string, error) {
	fs := flag.NewFlagSet("ones", flag.ContinueOnError)
	fs.SetOutput(out)
	mapping := statusMappings{}
	fs.Var(mapping, "status-map", "map ONES status ID to todo, doing or done; repeatable")
	endpoint := fs.String("url", "https://mcp.ones.cn/mcp", "ONES MCP URL")
	project := fs.String("project", "", "ONES project ID")
	projectName := fs.String("project-name", "", "exact ONES project name")
	issueType := fs.String("issue-type", "", "ONES issue type ID")
	issueTypeName := fs.String("issue-type-name", "", "exact ONES issue type name")
	tokenFile := fs.String("token-file", "", "file containing ONES MCP token")
	if err := fs.Parse(args); err != nil {
		return nil, err
	}
	if fs.NArg() != 0 || *tokenFile == "" {
		return nil, errors.New("--token-file is required; unexpected positional arguments are not allowed")
	}
	if (*project == "") == (*projectName == "") {
		return nil, errors.New("provide exactly one of --project or --project-name")
	}
	if (*issueType == "") == (*issueTypeName == "") {
		return nil, errors.New("provide exactly one of --issue-type or --issue-type-name")
	}
	if *issueTypeName != "" && *issueTypeName != "子任务" {
		return nil, errors.New("ONES task provider supports only the 子任务 issue type")
	}
	if (*projectName != "" && strings.TrimSpace(*projectName) == "") || (*issueTypeName != "" && strings.TrimSpace(*issueTypeName) == "") {
		return nil, errors.New("project and issue type names must not be blank")
	}
	u, err := url.Parse(*endpoint)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
		return nil, errors.New("ONES MCP URL must be HTTPS without embedded credentials")
	}
	tokenPath, err := filepath.Abs(*tokenFile)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(tokenPath)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
		return nil, errors.New("token file must be regular and accessible only by its owner")
	}

	client := clientFactory(*endpoint, tokenPath)
	if *projectName != "" {
		var result struct {
			Result  string `json:"result"`
			Message string `json:"message"`
			Data    struct {
				List []struct {
					ID   string `json:"id"`
					Name string `json:"name"`
				} `json:"list"`
			} `json:"data"`
		}
		if err = client.Call(ctx, "search_for_projects", map[string]any{"input": *projectName}, &result); err != nil {
			return nil, fmt.Errorf("search ONES projects: %w", err)
		}
		if err = check(result.Result, result.Message); err != nil {
			return nil, err
		}
		// 搜索至多返回 50 个项目，满页不能证明结果唯一。
		if len(result.Data.List) >= 50 {
			return nil, fmt.Errorf("project search returned 50 results and may be truncated; use --project with an exact ID")
		}
		var matches []namedID
		for _, item := range result.Data.List {
			if item.Name == *projectName {
				matches = append(matches, namedID{item.ID, item.Name})
			}
		}
		*project, err = selectNamed("project", *projectName, "--project", matches)
		if err != nil {
			return nil, err
		}
	}
	cursor := ""
	seen := map[string]bool{}
	found := false
	var matches []namedID
	for {
		if seen[cursor] {
			return nil, errors.New("repeated ONES issue type cursor")
		}
		seen[cursor] = true
		var types struct {
			Result     string `json:"result"`
			Message    string `json:"message"`
			IssueTypes []struct {
				ID   string `json:"id"`
				Name string `json:"name"`
			} `json:"issueTypes"`
			PageInfo struct {
				HasNext   bool   `json:"hasNextPage"`
				EndCursor string `json:"endCursor"`
			} `json:"pageInfo"`
		}
		params := map[string]any{"projectID": *project}
		if cursor != "" {
			params["cursor"] = cursor
		}
		if err = client.Call(ctx, "get_issue_types", params, &types); err != nil {
			return nil, fmt.Errorf("verify ONES issue types: %w", err)
		}
		if err = check(types.Result, types.Message); err != nil {
			return nil, err
		}
		for _, t := range types.IssueTypes {
			if *issueType != "" && t.ID == *issueType {
				if t.Name != "子任务" {
					return nil, fmt.Errorf("ONES task provider supports only 子任务; issue type %q is %q", t.ID, t.Name)
				}
				found = true
			}
			if *issueTypeName != "" && t.Name == *issueTypeName {
				matches = append(matches, namedID{t.ID, t.Name})
			}
		}
		if (found && *issueTypeName == "") || !types.PageInfo.HasNext {
			break
		}
		if types.PageInfo.EndCursor == "" || types.PageInfo.EndCursor == cursor {
			return nil, errors.New("invalid ONES issue type pagination")
		}
		cursor = types.PageInfo.EndCursor
		if n, parseErr := strconv.ParseUint(cursor, 10, 64); parseErr == nil {
			if n == ^uint64(0) {
				return nil, errors.New("ONES cursor overflow")
			}
			cursor = strconv.FormatUint(n+1, 10)
		}
	}
	if *issueTypeName != "" {
		*issueType, err = selectNamed("issue type", *issueTypeName, "--issue-type", matches)
		if err != nil {
			return nil, err
		}
	} else if !found {
		return nil, errors.New("issue type not found in ONES project")
	}

	var fields struct {
		Result  string `json:"result"`
		Message string `json:"message"`
	}
	if err = client.Call(ctx, "get_issue_fields", map[string]any{"projectID": *project, "issueTypeID": *issueType}, &fields); err != nil {
		return nil, fmt.Errorf("verify ONES fields: %w", err)
	}
	if err = check(fields.Result, fields.Message); err != nil {
		return nil, err
	}
	encoded, err := json.Marshal(mapping)
	if err != nil {
		return nil, err
	}
	return map[string]string{"url": *endpoint, "project": *project, "issue_type": *issueType, "token_file": tokenPath, "status_map": string(encoded)}, nil
}

// 名称重复时不猜测目标，输出稳定排序的候选 ID 供用户选择。
type namedID struct{ ID, Name string }

func selectNamed(kind, name, flagName string, matches []namedID) (string, error) {
	unique := map[string]namedID{}
	for _, m := range matches {
		if m.ID == "" {
			return "", fmt.Errorf("ONES %s %q has no ID", kind, name)
		}
		unique[m.ID] = m
	}
	if len(unique) == 0 {
		return "", fmt.Errorf("ONES %s named %q not found", kind, name)
	}
	if len(unique) == 1 {
		for id := range unique {
			return id, nil
		}
	}
	ids := make([]string, 0, len(unique))
	for id := range unique {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	var lines []string
	for _, id := range ids {
		lines = append(lines, fmt.Sprintf("  %s  %s", id, unique[id].Name))
	}
	return "", fmt.Errorf("multiple ONES %ss named %q; select an ID with %s:\n%s", kind, name, flagName, strings.Join(lines, "\n"))
}
