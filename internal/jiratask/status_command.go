package jiratask

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/url"
	"text/tabwriter"

	"mpcm/internal/output"
)

// StatusHelp 无需连接或网络即可显示，便于发现命令。
func StatusHelp(out io.Writer) error {
	_, err := fmt.Fprint(out, `Usage: mpcm provider task jira status list [--issue-type ID] [--formt-json]

List Jira statuses by issue type for the connected project. Requires a connected Jira provider and project browse permission. This is read-only; listed statuses are not necessarily executable transitions for a particular task.

Options:
  --issue-type ID  Limit results to a Jira issue type ID (optional)
  --formt-json     Output JSON instead of a table
  -h, --help       Show help

Example:
  mpcm provider task jira status list --issue-type 10004
`)
	return err
}

type projectStatus struct {
	IssueTypeID   string `json:"issue_type_id"`
	IssueTypeName string `json:"issue_type_name"`
	StatusID      string `json:"status_id"`
	StatusName    string `json:"status_name"`
	Category      string `json:"category"`
	State         string `json:"state"`
}

func statusCommand(ctx context.Context, args []string, settings map[string]string, client Client, out io.Writer) error {
	if len(args) == 0 || args[0] == "--help" || args[0] == "-h" {
		return StatusHelp(out)
	}
	for _, v := range args[1:] {
		if v == "--help" || v == "-h" {
			return StatusHelp(out)
		}
	}
	if args[0] != "list" {
		return fmt.Errorf("unknown Jira status command %q", args[0])
	}
	fs := flag.NewFlagSet("status list", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	typeID := fs.String("issue-type", "", "issue type ID")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return errors.New("status list takes no positional arguments")
	}
	if settings["project"] == "" || client == nil {
		return errors.New("Jira project and client are required")
	}
	var groups []struct {
		ID       string `json:"id"`
		Name     string `json:"name"`
		Statuses []struct {
			ID       string `json:"id"`
			Name     string `json:"name"`
			Category struct {
				Key string `json:"key"`
			} `json:"statusCategory"`
		} `json:"statuses"`
	}
	if err := client.Call(ctx, "GET", "/rest/api/3/project/"+url.PathEscape(settings["project"])+"/statuses", nil, &groups); err != nil {
		return err
	}
	if groups == nil {
		return errors.New("Jira returned no status list")
	}
	rows := []projectStatus{}
	found := false
	for _, group := range groups {
		if *typeID != "" && group.ID != *typeID {
			continue
		}
		found = true
		for _, v := range group.Statuses {
			state, _ := category(v.Category.Key)
			rows = append(rows, projectStatus{IssueTypeID: group.ID, IssueTypeName: group.Name, StatusID: v.ID, StatusName: v.Name, Category: v.Category.Key, State: string(state)})
		}
	}
	if *typeID != "" && !found {
		return fmt.Errorf("issue type %q not found in Jira project", *typeID)
	}
	if output.JSON(ctx) {
		return output.Write(out, true, rows)
	}
	w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	if _, err := fmt.Fprintln(w, "TYPE_ID\tTYPE\tSTATUS_ID\tSTATUS\tCATEGORY\tSTATE"); err != nil {
		return err
	}
	for _, v := range rows {
		if _, err := fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\n", v.IssueTypeID, v.IssueTypeName, v.StatusID, v.StatusName, v.Category, v.State); err != nil {
			return err
		}
	}
	return w.Flush()
}
