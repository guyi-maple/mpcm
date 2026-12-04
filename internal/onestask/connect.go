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
	"strconv"
	"strings"
)

// Connect verifies read-only project metadata before returning settings.
type statusMappings map[string]string

func (m statusMappings) String() string { return "ID=todo|doing|done" }
func (m statusMappings) Set(value string) error {
	id, status, ok := strings.Cut(value, "=")
	if !ok || strings.TrimSpace(id) == "" || !core.ValidTaskStatus(status) {
		return errors.New("--status-map requires ID=todo|doing|done")
	}
	if old, exists := m[id]; exists && old != status {
		return errors.New("conflicting status mapping")
	}
	m[id] = status
	return nil
}

func Connect(ctx context.Context, args []string, in io.Reader, out io.Writer) (map[string]string, error) {
	fs := flag.NewFlagSet("ones", flag.ContinueOnError)
	fs.SetOutput(out)
	mapping := statusMappings{}
	fs.Var(mapping, "status-map", "map ONES status ID to todo, doing or done; repeatable")
	endpoint := fs.String("url", "https://mcp.ones.cn/mcp", "ONES MCP URL")
	project := fs.String("project", "", "ONES project ID")
	issueType := fs.String("issue-type", "", "ONES issue type ID")
	tokenFile := fs.String("token-file", "", "file containing ONES MCP token")
	if err := fs.Parse(args); err != nil {
		return nil, err
	}
	if fs.NArg() != 0 || *project == "" || *issueType == "" || *tokenFile == "" {
		return nil, errors.New("--project, --issue-type and --token-file are required")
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
	client := HTTPClient{URL: *endpoint, TokenFile: tokenPath}
	var types struct {
		IssueTypes []struct {
			ID string `json:"id"`
		} `json:"issueTypes"`
		PageInfo struct {
			HasNext   bool   `json:"hasNextPage"`
			EndCursor string `json:"endCursor"`
		} `json:"pageInfo"`
	}
	cursor := ""
	found := false
	for {
		args := map[string]any{"projectID": *project}
		if cursor != "" {
			args["cursor"] = cursor
		}
		if err = client.Call(ctx, "get_issue_types", args, &types); err != nil {
			return nil, fmt.Errorf("verify ONES issue types: %w", err)
		}
		for _, t := range types.IssueTypes {
			if t.ID == *issueType {
				found = true
			}
		}
		if found || !types.PageInfo.HasNext {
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
	if !found {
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
