package jiratask

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"mpcm/internal/output"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

// Connect 使用只读请求校验项目，凭据仅保存在外部文件中。
func Connect(ctx context.Context, args []string, _ io.Reader, out io.Writer) (map[string]string, error) {
	fs := flag.NewFlagSet("jira", flag.ContinueOnError)
	fs.SetOutput(out)
	endpoint := fs.String("url", "", "Jira Cloud site URL")
	email := fs.String("email", "", "Atlassian account email")
	token := fs.String("token-file", "", "API token file")
	project := fs.String("project", "", "project key")
	issue := fs.String("issue-type", "", "issue type ID")
	sub := fs.String("subtask-type", "", "subtask issue type ID (optional)")
	if err := fs.Parse(args); err != nil {
		return nil, err
	}
	if fs.NArg() != 0 || *endpoint == "" || *email == "" || *token == "" || *project == "" || *issue == "" {
		return nil, errors.New("--url, --email, --token-file, --project and --issue-type are required")
	}
	u, err := url.Parse(*endpoint)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return nil, errors.New("Jira URL must be HTTPS without credentials, query or fragment")
	}
	path, err := filepath.Abs(*token)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
		return nil, errors.New("token file must be regular and accessible only by its owner")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(string(data)) == "" {
		return nil, errors.New("token file is empty")
	}
	settings := map[string]string{"url": strings.TrimRight(*endpoint, "/"), "email": *email, "token_file": path, "project": *project, "issue_type": *issue, "subtask_type": *sub}
	p := FromSettings(settings)
	if _, err = p.SelfCheck(ctx); err != nil {
		return nil, fmt.Errorf("check Jira project: %w", err)
	}
	return settings, nil
}
func ResolveSettings(settings map[string]string) (Provider, error) {
	if _, err := ParseStatusTargets(settings["status_targets"]); err != nil {
		return Provider{}, err
	}
	return FromSettings(settings), nil
}
func FromSettings(s map[string]string) Provider {
	targets, _ := ParseStatusTargets(s["status_targets"])
	return Provider{Client: CloudClient{URL: s["url"], Email: s["email"], TokenFile: s["token_file"]}, Project: s["project"], IssueType: s["issue_type"], SubtaskType: s["subtask_type"], StatusTargets: targets}
}
func Command(ctx context.Context, args []string, s map[string]string, _ io.Reader, out io.Writer) error {
	if len(args) == 0 || args[0] == "--help" || args[0] == "-h" {
		_, err := fmt.Fprintln(out, "Jira Cloud provider: info shows the configured site and project.")
		return err
	}
	if args[0] == "status" {
		return statusCommand(ctx, args[1:], s, FromSettings(s).Client, out)
	}
	if args[0] == "workflow" {
		return workflowCommand(ctx, args[1:], s, out)
	}
	if len(args) != 1 || args[0] != "info" {
		return errors.New("unknown Jira provider command")
	}
	return output.Write(out, output.JSON(ctx), map[string]string{"url": s["url"], "project": s["project"]})
}
