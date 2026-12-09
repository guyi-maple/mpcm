package jiratask

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
	"strconv"
	"strings"
	"text/tabwriter"

	"mpcm/internal/output"
)

type ProjectInfo struct {
	ID   string `json:"id"`
	Key  string `json:"key"`
	Name string `json:"name"`
}
type IssueTypeInfo struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Subtask bool   `json:"subtask"`
}

// discovery 使用独立的凭据参数，不读取或修改已连接的 provider。
func Discovery(ctx context.Context, args []string, out io.Writer) error {
	help := `Usage: mpcm provider task jira project list --url URL --email EMAIL --token-file FILE [--name TEXT]
       mpcm provider task jira issue-type list --url URL --email EMAIL --token-file FILE --project KEY
       mpcm provider task jira workflow show|transitions|set-status [options]
       mpcm provider task jira status list [--issue-type ID]

List visible Jira Cloud projects or issue types without connecting a provider. The discovery commands require all credential options. Workflow and status commands use the connected provider. --name filters project names and keys. The token file must be accessible only by its owner.

Options:
  --url URL          Jira Cloud HTTPS site URL
  --email EMAIL      Atlassian account email
  --token-file FILE  API token file
  --project KEY      Project key (required for issue-type list)
  --name TEXT        Project search text (optional for project list)
  --formt-json       Output JSON
  -h, --help         Show help
`
	for _, a := range args {
		if a == "--help" || a == "-h" {
			_, e := io.WriteString(out, help)
			return e
		}
	}
	if len(args) == 0 {
		_, e := io.WriteString(out, help)
		return e
	}
	if len(args) == 1 && (args[0] == "project" || args[0] == "issue-type") {
		_, e := io.WriteString(out, help)
		return e
	}
	if len(args) < 2 || (args[0] != "project" && args[0] != "issue-type") || args[1] != "list" {
		return errors.New("expected jira project list or jira issue-type list")
	}
	fs := flag.NewFlagSet("jira discovery", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	endpoint := fs.String("url", "", "site URL")
	email := fs.String("email", "", "email")
	token := fs.String("token-file", "", "token file")
	project := fs.String("project", "", "project key")
	name := fs.String("name", "", "name filter")
	if err := fs.Parse(args[2:]); err != nil {
		return err
	}
	if fs.NArg() != 0 || *endpoint == "" || *email == "" || *token == "" {
		return errors.New("--url, --email and --token-file are required")
	}
	if args[0] == "issue-type" && (*project == "" || *name != "") {
		return errors.New("issue-type list requires --project and does not accept --name")
	}
	if args[0] == "project" && *project != "" {
		return errors.New("project list does not accept --project")
	}
	u, err := url.Parse(*endpoint)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return errors.New("Jira URL must be HTTPS without credentials, query or fragment")
	}
	info, err := os.Stat(*token)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
		return errors.New("token file must be regular and accessible only by its owner")
	}
	data, err := os.ReadFile(*token)
	if err != nil {
		return err
	}
	if strings.TrimSpace(string(data)) == "" {
		return errors.New("token file is empty")
	}
	return discover(ctx, args[0], *project, *name, CloudClient{URL: *endpoint, Email: *email, TokenFile: *token}, out)
}
func discover(ctx context.Context, kind, project, name string, client Client, out io.Writer) error {
	if kind == "issue-type" {
		var result struct {
			Types []IssueTypeInfo `json:"issueTypes"`
		}
		if err := client.Call(ctx, "GET", "/rest/api/3/project/"+url.PathEscape(project), nil, &result); err != nil {
			return err
		}
		if result.Types == nil {
			return errors.New("Jira response missing issue types")
		}
		if output.JSON(ctx) {
			return output.Write(out, true, result.Types)
		}
		w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
		fmt.Fprintln(w, "ID\tNAME\tSUBTASK")
		for _, v := range result.Types {
			fmt.Fprintf(w, "%s\t%s\t%t\n", v.ID, v.Name, v.Subtask)
		}
		return w.Flush()
	}
	projects := []ProjectInfo{}
	start := 0
	seen := map[string]bool{}
	for {
		q := url.Values{"startAt": {strconv.Itoa(start)}, "maxResults": {"50"}}
		if name != "" {
			q.Set("query", name)
		}
		var page struct {
			Values  []ProjectInfo `json:"values"`
			IsLast  bool          `json:"isLast"`
			StartAt int           `json:"startAt"`
		}
		if err := client.Call(ctx, "GET", "/rest/api/3/project/search?"+q.Encode(), nil, &page); err != nil {
			return err
		}
		if page.StartAt != start {
			return errors.New("Jira returned unexpected project pagination offset")
		}
		for _, p := range page.Values {
			if p.ID == "" || p.Key == "" || seen[p.ID] {
				return errors.New("Jira returned invalid or duplicate project")
			}
			seen[p.ID] = true
			projects = append(projects, p)
		}
		if page.IsLast {
			break
		}
		if len(page.Values) == 0 {
			return errors.New("Jira returned incomplete project pagination")
		}
		start += len(page.Values)
	}
	if output.JSON(ctx) {
		return output.Write(out, true, projects)
	}
	w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "KEY\tNAME\tID")
	for _, p := range projects {
		fmt.Fprintf(w, "%s\t%s\t%s\n", p.Key, p.Name, p.ID)
	}
	return w.Flush()
}
