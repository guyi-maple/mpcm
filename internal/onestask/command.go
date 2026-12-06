package onestask

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"mpcm/internal/core"
	"mpcm/internal/output"
	"os"
	"strconv"
	"strings"
	"text/tabwriter"
)

// Command handles provider-specific commands for the selected ONES provider.
func Command(ctx context.Context, args []string, settings map[string]string, in io.Reader, out io.Writer) error {
	return commandWithInput(ctx, args, settings, in, out, HTTPClient{URL: settings["url"], TokenFile: settings["token_file"]})
}
func command(ctx context.Context, args []string, settings map[string]string, out io.Writer, client Client) error {
	return commandWithInput(ctx, args, settings, strings.NewReader(""), out, client)
}
func commandWithInput(ctx context.Context, args []string, settings map[string]string, in io.Reader, out io.Writer, client Client) error {
	if len(args) == 0 || args[0] == "--help" || args[0] == "-h" {
		_, err := fmt.Fprintln(out, "ONES task provider commands:\n  info             Show configured project and work item type\n  project search   Search projects by name\n  issue-type list  List project work item types\n  iteration list   List project iterations\n  iteration search Search project iterations by name\n  requirement list List iteration requirements\n  requirement approve Approve all iteration requirements\n  requirement reconcile Recheck direct subtasks and complete a requirement\n  task create      Create a subtask under a requirement\n  workflow         Show or configure requirement workflow\n  status list      List ONES project status IDs\n  status mappings  Show configured status mappings\n  --help           Show this help")
		return err
	}
	switch args[0] {
	case "workflow":
		return workflowCommand(ctx, args[1:], settings, out)
	case "info":
		if len(args) == 2 && (args[1] == "--help" || args[1] == "-h") {
			_, err := fmt.Fprintln(out, "Usage: mpcm provider task ones info")
			return err
		}
		if len(args) != 1 {
			return errors.New("info takes no arguments")
		}
		return output.Write(out, output.JSON(ctx), map[string]string{"url": settings["url"], "project": settings["project"], "issue_type": settings["issue_type"]})
	case "requirement":
		if len(args) == 1 || args[1] == "--help" || args[1] == "-h" {
			_, err := fmt.Fprintln(out, "Usage: mpcm provider task ones requirement list|approve|reconcile --iteration ID\n\nList or approve requirements, or reconcile completion with --requirement ID.")
			return err
		}
		if args[1] != "list" && args[1] != "approve" && args[1] != "reconcile" {
			return fmt.Errorf("unknown requirement command %q", args[1])
		}
		fs := flag.NewFlagSet("requirement list", flag.ContinueOnError)
		fs.SetOutput(out)
		iteration := fs.String("iteration", "", "ONES iteration ID (required)")
		requirement := fs.String("requirement", "", "requirement ID (required for reconcile)")
		if err := fs.Parse(args[2:]); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				return nil
			}
			return err
		}
		if fs.NArg() != 0 || strings.TrimSpace(*iteration) == "" {
			return errors.New("requirement list requires --iteration ID")
		}
		if args[1] == "reconcile" && strings.TrimSpace(*requirement) == "" {
			return core.NotApplied(errors.New("requirement reconcile requires --requirement ID"))
		}
		if args[1] != "reconcile" && *requirement != "" {
			return core.NotApplied(errors.New("--requirement is only supported by reconcile"))
		}
		workflow, err := ParseWorkflowConfig(settings["workflow_config"])
		if err != nil {
			return err
		}
		p := Provider{Client: client, ProjectID: settings["project"], IssueTypeID: settings["issue_type"], Workflow: workflow}
		if raw := settings["status_map"]; raw != "" {
			if err := json.Unmarshal([]byte(raw), &p.StatusMap); err != nil {
				return core.NotApplied(err)
			}
		}
		requirements, err := p.ListRequirements(ctx, core.ProviderIteration{ID: *iteration})
		if err != nil {
			return err
		}
		if args[1] == "list" {
			return output.Write(out, output.JSON(ctx), requirements)
		}
		if args[1] == "reconcile" {
			found := false
			for _, req := range requirements {
				if req.ID == *requirement {
					found = true
					break
				}
			}
			if !found {
				return core.NotApplied(fmt.Errorf("requirement %q not found in ONES iteration %q", *requirement, *iteration))
			}
			if err := p.completeRequirementIfReady(ctx, *requirement, ""); err != nil {
				return fmt.Errorf("reconcile requirement %q: %w", *requirement, err)
			}
			var d detailResult
			if err := p.Client.Call(ctx, "get_issue_details", map[string]any{"issueID": *requirement}, &d); err != nil {
				return err
			}
			if err := check(d.Result, d.Message); err != nil {
				return err
			}
			return output.Write(out, output.JSON(ctx), map[string]string{"requirement": *requirement, "status": d.Data.Status.Name})
		}
		type result struct {
			ID     string `json:"id"`
			Status string `json:"status"`
			Error  string `json:"error,omitempty"`
		}
		results := make([]result, 0, len(requirements))
		failed := 0
		for _, req := range requirements {
			if err := p.transitionRequirement(ctx, req.ID, p.workflowName("approved")); err != nil {
				failed++
				results = append(results, result{ID: req.ID, Status: "failed", Error: err.Error()})
			} else {
				results = append(results, result{ID: req.ID, Status: "approved"})
			}
		}
		if err := output.Write(out, output.JSON(ctx), results); err != nil {
			return err
		}
		if failed > 0 {
			return fmt.Errorf("%d of %d requirements failed; review results and reconcile before retrying", failed, len(results))
		}
		return nil
	case "task":
		if len(args) == 1 || args[1] == "--help" || args[1] == "-h" {
			_, err := fmt.Fprintln(out, "Usage: mpcm provider task ones task create --iteration ID --requirement ID --title TEXT [--description TEXT | --description-file FILE]")
			return core.NotApplied(err)
		}
		if args[1] != "create" {
			return fmt.Errorf("unknown ONES task command %q", args[1])
		}
		fs := flag.NewFlagSet("task create", flag.ContinueOnError)
		fs.SetOutput(out)
		iteration := fs.String("iteration", "", "ONES iteration ID (required)")
		requirement := fs.String("requirement", "", "parent ONES requirement ID (required)")
		title := fs.String("title", "", "task title (required)")
		description := fs.String("description", "", "task description text")
		descriptionFile := fs.String("description-file", "", "description file, or - for stdin")
		if err := fs.Parse(args[2:]); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				return nil
			}
			return core.NotApplied(err)
		}
		if fs.NArg() != 0 || strings.TrimSpace(*iteration) == "" || strings.TrimSpace(*requirement) == "" || strings.TrimSpace(*title) == "" {
			return core.NotApplied(errors.New("task create requires --iteration, --requirement and --title"))
		}
		descriptionSet, fileSet := false, false
		fs.Visit(func(f *flag.Flag) {
			if f.Name == "description" {
				descriptionSet = true
			}
			if f.Name == "description-file" {
				fileSet = true
			}
		})
		if descriptionSet && fileSet {
			return core.NotApplied(errors.New("--description and --description-file cannot be used together"))
		}
		if fileSet {
			if *descriptionFile == "" {
				return core.NotApplied(errors.New("--description-file requires a path or -"))
			}
			var data []byte
			var err error
			if *descriptionFile == "-" {
				data, err = io.ReadAll(in)
			} else {
				data, err = os.ReadFile(*descriptionFile)
			}
			if err != nil {
				return core.NotApplied(err)
			}
			*description = string(data)
		}
		var statusMap map[string]string
		if raw := settings["status_map"]; raw != "" {
			if err := json.Unmarshal([]byte(raw), &statusMap); err != nil {
				return core.NotApplied(err)
			}
		}
		workflow, err := ParseWorkflowConfig(settings["workflow_config"])
		if err != nil {
			return core.NotApplied(err)
		}
		p := Provider{Client: client, ProjectID: settings["project"], IssueTypeID: settings["issue_type"], StatusMap: statusMap, Workflow: workflow}
		if err := p.ValidateTaskType(ctx); err != nil {
			return core.NotApplied(err)
		}
		reqs, err := p.ListRequirements(ctx, core.ProviderIteration{ID: *iteration})
		if err != nil {
			return core.NotApplied(err)
		}
		found := false
		for _, r := range reqs {
			if r.ID == *requirement {
				found = true
				break
			}
		}
		if !found {
			return core.NotApplied(fmt.Errorf("requirement %q not found in ONES iteration %q", *requirement, *iteration))
		}
		// 在创建子任务前发现项目缺少目标状态，避免制造可预见的部分成功。
		if _, err := p.requirementStatusID(ctx, p.workflowName("design")); err != nil {
			return core.NotApplied(err)
		}
		task, err := p.CreateInIteration(ctx, core.Task{Title: *title, Description: *description, ParentID: *requirement}, core.ProviderIteration{ID: *iteration})
		if err != nil {
			return err
		}
		if err := p.transitionRequirement(ctx, *requirement, p.workflowName("design")); err != nil {
			return fmt.Errorf("ONES task %q created, but requirement %q status update failed; reconcile before retrying: %w", task.ID, *requirement, err)
		}
		return output.Write(out, output.JSON(ctx), task)
	case "status":
		if len(args) == 1 || (len(args) == 2 && (args[1] == "--help" || args[1] == "-h")) {
			_, err := fmt.Fprintln(out, "Usage: mpcm provider task ones status list|mappings\n  list      List ONES project status IDs and names\n  mappings  Show configured ID-to-unified-status mappings")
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
			return writeResult(out, result, output.JSON(ctx))
		case "mappings":
			raw := settings["status_map"]
			if raw == "" {
				raw = "{}"
			}
			var mapping map[string]string
			if err := json.Unmarshal([]byte(raw), &mapping); err != nil {
				return err
			}
			return output.Write(out, output.JSON(ctx), mapping)
		default:
			return fmt.Errorf("unknown status command %q", args[1])
		}
	case "iteration":
		if len(args) == 1 || args[1] == "--help" || args[1] == "-h" {
			_, err := fmt.Fprintln(out, "Usage: mpcm provider task ones iteration <list|search> [options]\n\nCommands:\n  list    List project iterations\n  search  Search project iterations by name\n\nRun either command with --help for options.")
			return err
		}
		action := args[1]
		if action != "list" && action != "search" {
			return fmt.Errorf("unknown iteration command %q", action)
		}
		fs := flag.NewFlagSet("iteration "+action, flag.ContinueOnError)
		fs.SetOutput(out)
		project := fs.String("project", settings["project"], "ONES project ID (defaults to connected project)")
		jsonOutput := fs.Bool("formt-json", false, "output JSON instead of a table")
		var name *string
		if action == "search" {
			name = fs.String("name", "", "iteration name keyword (required)")
		}
		if err := fs.Parse(args[2:]); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				return nil
			}
			return err
		}
		if fs.NArg() != 0 || strings.TrimSpace(*project) == "" {
			return errors.New("iteration command requires a project ID and no positional arguments")
		}
		params := map[string]any{"projectID": *project}
		if action == "search" {
			if strings.TrimSpace(*name) == "" {
				return errors.New("iteration search requires --name")
			}
			params["input"] = *name
		}
		var result json.RawMessage
		if err := client.Call(ctx, "search_for_sprints", params, &result); err != nil {
			return err
		}
		if err := payloadError(result); err != nil {
			return err
		}
		if *jsonOutput || output.JSON(ctx) {
			return writeResult(out, result, true)
		}
		return printIterations(out, result)
	case "project":
		if len(args) == 1 || args[1] == "--help" || args[1] == "-h" {
			_, err := fmt.Fprintln(out, "Usage: mpcm provider task ones project search --name NAME")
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
		return writeResult(out, result, output.JSON(ctx))
	case "issue-type":
		if len(args) == 1 || args[1] == "--help" || args[1] == "-h" {
			_, err := fmt.Fprintln(out, "Usage: mpcm provider task ones issue-type list [--project ID]")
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
		return output.Write(out, output.JSON(ctx), types)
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
func writeResult(out io.Writer, raw json.RawMessage, jsonMode bool) error {
	var v any
	decoder := json.NewDecoder(strings.NewReader(string(raw)))
	decoder.UseNumber()
	if err := decoder.Decode(&v); err != nil {
		return err
	}
	return output.Write(out, jsonMode, v)
}

// 默认输出适合终端阅读的表格，JSON 保留服务原始结构供脚本使用。
func printIterations(out io.Writer, raw json.RawMessage) error {
	var response struct {
		Data struct {
			List []struct {
				ID     string `json:"id"`
				Name   string `json:"name"`
				Status struct {
					Name string `json:"name"`
				} `json:"status"`
				Owner struct {
					Name string `json:"name"`
				} `json:"owner"`
				Start string `json:"planStartTime"`
				End   string `json:"planEndTime"`
			} `json:"list"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &response); err != nil {
		return fmt.Errorf("invalid ONES iteration response: %w", err)
	}
	w := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
	if _, err := fmt.Fprintln(w, "ID\tNAME\tSTATUS\tOWNER\tSTART\tEND"); err != nil {
		return err
	}
	for _, it := range response.Data.List {
		clean := func(s string) string { return strings.NewReplacer("\t", " ", "\n", " ", "\r", " ").Replace(s) }
		if _, err := fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\n", clean(it.ID), clean(it.Name), clean(it.Status.Name), clean(it.Owner.Name), clean(it.Start), clean(it.End)); err != nil {
			return err
		}
	}
	return w.Flush()
}
