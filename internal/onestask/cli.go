package onestask

import (
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"
)

func CommandHelp(args []string, out io.Writer) error {
	if len(args) > 0 && args[0] == "workflow" {
		_, err := fmt.Fprintln(out, "Usage: mpcm provider task ones workflow show|transitions|set-status|set-route|set-transition\n  show displays semantic workflow steps\n  transitions --task ID\n  set-status --step STEP --name NAME\n  set-route --from NAME --to NAME [--via NAME]\n  set-transition --state doing|done --id WORKFLOW_ID\n  --formt-json outputs JSON")
		return err
	}
	if len(args) > 0 && args[0] == "check" {
		_, err := fmt.Fprintln(out, "Usage: mpcm provider task ones check --requirement ID [--formt-json]")
		return err
	}
	if len(args) > 0 {
		descriptions := map[string]string{
			"info":             "Show configured ONES project and issue type.",
			"project":          "Commands: search --name NAME. Search ONES projects by name.",
			"project search":   "Search ONES projects. Requires --name NAME.",
			"issue-type":       "Commands: list [--project ID].",
			"issue-type list":  "List issue types in the configured project. --project ID overrides the project.",
			"iteration":        "Commands: list, search. List or search ONES project iterations.",
			"iteration list":   "List project iterations. --project ID overrides the configured project.",
			"iteration search": "Search project iterations. Requires --name NAME; --project ID is optional.",
			"requirement":      "Commands: list --iteration ID.",
			"requirement list": "List requirements in the specified ONES iteration. Requires --iteration ID.",
			"status":           "Commands: list, mappings.",
			"status list":      "List ONES project status IDs and names.",
			"status mappings":  "Show configured status ID mappings.",
		}
		key := strings.Join(args, " ")
		description := descriptions[key]
		if description == "" {
			return fmt.Errorf("unknown ONES command %q", key)
		}
		_, err := fmt.Fprintf(out, "Usage: mpcm provider task ones %s [options]\n\n%s\n\nOptions: --formt-json, --help\n", key, description)
		return err
	}
	_, err := fmt.Fprintln(out, "Usage: mpcm provider task ones COMMAND\n\nONES commands: info, project search, issue-type list, iteration list, iteration search, requirement list, status list|mappings, workflow, check\nOptions: --formt-json, --help")
	return err
}
func ConnectHelp(out io.Writer) error {
	_, err := fmt.Fprintln(out, `Usage:
  mpcm provider task connect ones [options]

Options:
  --project ID          ONES project ID, or use --project-name NAME
  --project-name NAME   Exact project name, or use --project ID
  --issue-type ID       ONES subtask type ID, or use --issue-type-name 子任务
  --issue-type-name NAME  Exact subtask type name
  --token-file FILE     Owner-only token file (required)
  --url URL             HTTPS MCP endpoint (default: https://mcp.ones.cn/mcp)
  --status-map ID=STATE  Map a status to todo, doing or done; repeatable
  --formt-json          Output JSON
  -h, --help            Show help

Selection:
  Select exactly one project and one issue type. The issue type must be 子任务.

Status mapping:
  Explicit ID mappings override backend status categories.

Configuration:
  Checks project metadata and saves settings locally; the token contents are not saved.

Examples:
  mpcm provider task connect ones --project PROJECT_ID --issue-type TYPE_ID --token-file /path/to/token`)
	return err
}
func Complete(args []string, word string) ([]string, cobra.ShellCompDirective) {
	if len(args) == 0 {
		return []string{"info", "project", "issue-type", "iteration", "requirement", "status", "workflow", "check"}, cobra.ShellCompDirectiveNoFileComp
	}
	if len(args) == 1 {
		switch args[0] {
		case "project":
			return []string{"search"}, cobra.ShellCompDirectiveNoFileComp
		case "issue-type", "requirement":
			return []string{"list"}, cobra.ShellCompDirectiveNoFileComp
		case "iteration":
			return []string{"list", "search"}, cobra.ShellCompDirectiveNoFileComp
		case "status":
			return []string{"list", "mappings"}, cobra.ShellCompDirectiveNoFileComp
		case "workflow":
			return []string{"show", "transitions", "set-status", "set-route", "set-transition"}, cobra.ShellCompDirectiveNoFileComp
		}
	}
	if len(args) > 2 && args[0] == "workflow" && args[1] == "set-status" && args[len(args)-1] == "--step" && !strings.HasPrefix(word, "-") {
		return []string{"planning", "design", "approved", "development", "development_done"}, cobra.ShellCompDirectiveNoFileComp
	}
	if len(args) > 1 && args[len(args)-1] == "--state" && !strings.HasPrefix(word, "-") {
		return []string{"doing", "done"}, cobra.ShellCompDirectiveNoFileComp
	}
	if strings.HasPrefix(word, "-") {
		options := []string{"--help", "--formt-json"}
		switch args[0] {
		case "check":
			options = append(options, "--requirement")
		case "project":
			options = append(options, "--name")
		case "issue-type":
			options = append(options, "--project")
		case "iteration":
			options = append(options, "--project", "--name")
		case "requirement":
			options = append(options, "--iteration")
		case "workflow":
			if len(args) > 1 {
				switch args[1] {
				case "transitions":
					options = append(options, "--task")
				case "set-status":
					options = append(options, "--step", "--name")
				case "set-route":
					options = append(options, "--from", "--to", "--via")
				case "set-transition":
					options = append(options, "--state", "--id")
				}
			}
		}
		return options, cobra.ShellCompDirectiveNoFileComp
	}
	return nil, cobra.ShellCompDirectiveNoFileComp
}
func ConnectOptions() []string {
	return []string{"--url", "--project", "--project-name", "--issue-type", "--issue-type-name", "--token-file", "--status-map", "--formt-json", "--help"}
}

func CompleteConnect(args []string, word string) ([]string, cobra.ShellCompDirective) {
	if len(args) > 0 && args[len(args)-1] == "--token-file" && !strings.HasPrefix(word, "-") {
		return nil, cobra.ShellCompDirectiveDefault
	}
	return ConnectOptions(), cobra.ShellCompDirectiveNoFileComp
}
