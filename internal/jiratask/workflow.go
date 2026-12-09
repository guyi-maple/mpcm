package jiratask

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/url"
	"strings"

	"mpcm/internal/core"
	"mpcm/internal/output"
)

func ParseStatusTargets(raw string) (map[string]string, error) {
	targets := map[string]string{}
	if raw == "" {
		return targets, nil
	}
	if err := json.Unmarshal([]byte(raw), &targets); err != nil || targets == nil {
		return nil, errors.New("invalid Jira status targets")
	}
	for k, v := range targets {
		if !core.ValidTaskStatus(core.TaskStatus(k)) || strings.TrimSpace(v) == "" || strings.TrimSpace(v) != v {
			return nil, fmt.Errorf("invalid Jira status target %q", k)
		}
	}
	return targets, nil
}
func WorkflowHelp(out io.Writer) error {
	_, err := fmt.Fprint(out, `Usage: mpcm provider task jira workflow show
       mpcm provider task jira workflow transitions --task KEY
       mpcm provider task jira workflow set-status --state doing|done --id STATUS_ID

Show configured targets, inspect an issue's current executable Jira transitions, or save a target status ID for a unified state. Requires a connected Jira provider. Settings are local; no Jira status is changed.
Options: --task KEY, --state STATE, --id STATUS_ID, --formt-json, --help
Examples:
  mpcm provider task jira workflow transitions --task SCRUM-7
  mpcm provider task jira workflow set-status --state doing --id 3
`)
	return err
}
func workflowCommand(ctx context.Context, args []string, s map[string]string, out io.Writer) error {
	if len(args) == 0 {
		return WorkflowHelp(out)
	}
	for _, a := range args {
		if a == "--help" || a == "-h" {
			return WorkflowHelp(out)
		}
	}
	targets, err := ParseStatusTargets(s["status_targets"])
	if err != nil {
		return err
	}
	switch args[0] {
	case "show":
		if len(args) != 1 {
			return errors.New("workflow show takes no arguments")
		}
		return output.Write(out, output.JSON(ctx), targets)
	case "set-status":
		fs := flag.NewFlagSet("set-status", flag.ContinueOnError)
		fs.SetOutput(io.Discard)
		state := fs.String("state", "", "unified state")
		id := fs.String("id", "", "status ID")
		if err = fs.Parse(args[1:]); err != nil {
			return err
		}
		if fs.NArg() != 0 || (*state != "doing" && *state != "done") || strings.TrimSpace(*id) == "" || strings.TrimSpace(*id) != *id {
			return errors.New("set-status requires --state doing|done and --id STATUS_ID")
		}
		targets[*state] = *id
		b, e := json.Marshal(targets)
		if e != nil {
			return e
		}
		s["status_targets"] = string(b)
		return output.Write(out, output.JSON(ctx), map[string]any{"status": "updated", "targets": targets})
	case "transitions":
		fs := flag.NewFlagSet("transitions", flag.ContinueOnError)
		fs.SetOutput(io.Discard)
		task := fs.String("task", "", "task key")
		if err = fs.Parse(args[1:]); err != nil {
			return err
		}
		if fs.NArg() != 0 || strings.TrimSpace(*task) == "" {
			return errors.New("transitions requires --task KEY")
		}
		var result struct {
			Transitions []struct {
				ID   string `json:"id"`
				Name string `json:"name"`
				To   struct {
					ID       string `json:"id"`
					Name     string `json:"name"`
					Category struct {
						Key string `json:"key"`
					} `json:"statusCategory"`
				} `json:"to"`
			} `json:"transitions"`
		}
		client := FromSettings(s).Client
		if err = client.Call(ctx, "GET", "/rest/api/3/issue/"+url.PathEscape(*task)+"/transitions", nil, &result); err != nil {
			return err
		}
		rows := []map[string]string{}
		for _, v := range result.Transitions {
			state, _ := category(v.To.Category.Key)
			rows = append(rows, map[string]string{"transition_id": v.ID, "name": v.Name, "status_id": v.To.ID, "status_name": v.To.Name, "state": string(state)})
		}
		return output.Write(out, output.JSON(ctx), rows)
	default:
		return fmt.Errorf("unknown Jira workflow command %q", args[0])
	}
}
