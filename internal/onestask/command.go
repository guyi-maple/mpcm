package onestask

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// Command handles provider-specific commands for the selected ONES provider.
func Command(ctx context.Context, args []string, settings map[string]string, in io.Reader, out io.Writer) error {
	return command(ctx, args, settings, out, HTTPClient{URL: settings["url"], TokenFile: settings["token_file"]})
}
func command(ctx context.Context, args []string, settings map[string]string, out io.Writer, client Client) error {
	if len(args) == 0 || args[0] == "--help" || args[0] == "-h" {
		_, err := fmt.Fprintln(out, "ONES task provider commands:\n  info             Show configured project and work item type\n  project search   Search projects by name\n  issue-type list  List project work item types\n  status list      List ONES project status IDs\n  status mappings  Show configured status mappings\n  --help           Show this help")
		return err
	}
	switch args[0] {
	case "info":
		if len(args) == 2 && (args[1] == "--help" || args[1] == "-h") {
			_, err := fmt.Fprintln(out, "Usage: mpcm provider task info")
			return err
		}
		if len(args) != 1 {
			return errors.New("info takes no arguments")
		}
		return json.NewEncoder(out).Encode(map[string]string{"url": settings["url"], "project": settings["project"], "issue_type": settings["issue_type"]})
	case "status":
		if len(args) == 1 || (len(args) == 2 && (args[1] == "--help" || args[1] == "-h")) {
			_, err := fmt.Fprintln(out, "Usage: mpcm provider task status list|mappings\n  list      List ONES project status IDs and names as JSON\n  mappings  Show configured ID-to-unified-status mappings as JSON")
			return err
		}
		if len(args) != 2 {
			return errors.New("status accepts list or mappings")
		}
		switch args[1] {
		case "list":
			var result json.RawMessage
			if err := client.Call(ctx, "get_issue_status", map[string]any{"projectID": settings["project"]}, &result); err != nil {
				return err
			}
			if err := payloadError(result); err != nil {
				return err
			}
			return writeJSON(out, result)
		case "mappings":
			raw := settings["status_map"]
			if raw == "" {
				raw = "{}"
			}
			var mapping map[string]string
			if err := json.Unmarshal([]byte(raw), &mapping); err != nil {
				return err
			}
			return json.NewEncoder(out).Encode(mapping)
		default:
			return fmt.Errorf("unknown status command %q", args[1])
		}
	case "project":
		if len(args) == 1 || args[1] == "--help" || args[1] == "-h" {
			_, err := fmt.Fprintln(out, "Usage: mpcm provider task project search --name NAME")
			return err
		}
		if args[1] != "search" {
			return fmt.Errorf("unknown project command %q", args[1])
		}
		fs := flag.NewFlagSet("project search", flag.ContinueOnError)
		fs.SetOutput(out)
		name := fs.String("name", "", "project name keyword")
		if err := fs.Parse(args[2:]); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				return nil
			}
			return err
		}
		if fs.NArg() != 0 || strings.TrimSpace(*name) == "" {
			return errors.New("project search requires --name")
		}
		var result json.RawMessage
		if err := client.Call(ctx, "search_for_projects", map[string]any{"input": *name}, &result); err != nil {
			return err
		}
		if err := payloadError(result); err != nil {
			return err
		}
		return writeJSON(out, result)
	case "issue-type":
		if len(args) == 1 || args[1] == "--help" || args[1] == "-h" {
			_, err := fmt.Fprintln(out, "Usage: mpcm provider task issue-type list [--project ID]")
			return err
		}
		if args[1] != "list" {
			return fmt.Errorf("unknown issue-type command %q", args[1])
		}
		fs := flag.NewFlagSet("issue-type list", flag.ContinueOnError)
		fs.SetOutput(out)
		project := fs.String("project", settings["project"], "project ID")
		if err := fs.Parse(args[2:]); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				return nil
			}
			return err
		}
		if fs.NArg() != 0 || *project == "" {
			return errors.New("issue-type list requires a project ID")
		}
		types := []json.RawMessage{}
		cursor := ""
		seen := map[string]bool{}
		for {
			if seen[cursor] {
				return errors.New("repeated issue type cursor")
			}
			seen[cursor] = true
			params := map[string]any{"projectID": *project}
			if cursor != "" {
				params["cursor"] = cursor
			}
			var r struct {
				Result     string            `json:"result"`
				Message    string            `json:"message"`
				IssueTypes []json.RawMessage `json:"issueTypes"`
				PageInfo   struct {
					HasNext   bool   `json:"hasNextPage"`
					EndCursor string `json:"endCursor"`
				} `json:"pageInfo"`
			}
			if err := client.Call(ctx, "get_issue_types", params, &r); err != nil {
				return err
			}
			if err := check(r.Result, r.Message); err != nil {
				return err
			}
			types = append(types, r.IssueTypes...)
			if !r.PageInfo.HasNext {
				break
			}
			cursor = r.PageInfo.EndCursor
			if cursor == "" {
				return errors.New("missing issue type cursor")
			}
			if n, err := strconv.ParseUint(cursor, 10, 64); err == nil {
				if n == ^uint64(0) {
					return errors.New("issue type cursor overflow")
				}
				cursor = strconv.FormatUint(n+1, 10)
			}
		}
		return json.NewEncoder(out).Encode(types)
	default:
		return fmt.Errorf("unknown ONES task provider command %q", args[0])
	}
}
func payloadError(raw json.RawMessage) error {
	var v struct {
		Result  string `json:"result"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(raw, &v); err != nil {
		return fmt.Errorf("invalid ONES response: %w", err)
	}
	return check(v.Result, v.Message)
}
func writeJSON(out io.Writer, raw json.RawMessage) error {
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return err
	}
	return json.NewEncoder(out).Encode(v)
}
