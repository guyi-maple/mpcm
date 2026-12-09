package jiratask

import (
	"context"
	"fmt"
	"github.com/spf13/cobra"
	"io"
	"strings"
)

func CommandHelp(args []string, out io.Writer) error {
	if len(args) > 0 {
		switch args[0] {
		case "workflow":
			return WorkflowHelp(out)
		case "status":
			return StatusHelp(out)
		}
	}
	return Discovery(context.Background(), []string{"--help"}, out)
}
func ConnectHelp(out io.Writer) error {
	_, err := fmt.Fprintln(out, `Usage: mpcm provider task connect jira --url URL --email EMAIL --token-file FILE --project KEY --issue-type ID [--subtask-type ID]

Options:
  --url URL          Jira Cloud HTTPS site URL (required)
  --email EMAIL      Atlassian account email (required)
  --token-file FILE  Owner-only API token file (required)
  --project KEY      Project key (required)
  --issue-type ID    Story issue type ID (required)
  --subtask-type ID  Subtask issue type ID
  --formt-json       Output JSON
  -h, --help         Show help

Checks project access and saves configuration locally.
Example: mpcm provider task connect jira --url https://example.atlassian.net --email user@example.com --token-file ~/.jira-token --project PROJ --issue-type 10001`)
	return err
}
func CanRunWithoutConnection(args []string) bool {
	return len(args) > 0 && (args[0] == "project" || args[0] == "issue-type")
}
func Complete(args []string, word string) ([]string, cobra.ShellCompDirective) {
	if len(args) == 0 {
		return []string{"project", "issue-type", "workflow", "status"}, cobra.ShellCompDirectiveNoFileComp
	}
	if len(args) == 1 {
		if args[0] == "workflow" {
			return []string{"show", "set-status", "transitions"}, cobra.ShellCompDirectiveNoFileComp
		}
		return []string{"list"}, cobra.ShellCompDirectiveNoFileComp
	}
	if args[len(args)-1] == "--token-file" && !strings.HasPrefix(word, "-") {
		return nil, cobra.ShellCompDirectiveDefault
	}
	if args[0] == "workflow" && args[len(args)-1] == "--state" && !strings.HasPrefix(word, "-") {
		return []string{"doing", "done"}, cobra.ShellCompDirectiveNoFileComp
	}
	if strings.HasPrefix(word, "-") {
		options := []string{"--formt-json", "--help"}
		switch args[0] {
		case "workflow":
			if args[1] == "transitions" {
				options = append(options, "--task")
			} else if args[1] == "set-status" {
				options = append(options, "--state", "--id")
			}
		case "status":
			options = append(options, "--issue-type")
		case "project":
			options = append(options, "--url", "--email", "--token-file", "--name")
		case "issue-type":
			options = append(options, "--url", "--email", "--token-file", "--project")
		}
		return options, cobra.ShellCompDirectiveNoFileComp
	}
	return nil, cobra.ShellCompDirectiveNoFileComp
}
func ConnectOptions() []string {
	return []string{"--url", "--email", "--token-file", "--project", "--issue-type", "--subtask-type", "--formt-json", "--help"}
}

func CompleteConnect(args []string, word string) ([]string, cobra.ShellCompDirective) {
	if len(args) > 0 && args[len(args)-1] == "--token-file" && !strings.HasPrefix(word, "-") {
		return nil, cobra.ShellCompDirectiveDefault
	}
	return ConnectOptions(), cobra.ShellCompDirectiveNoFileComp
}
