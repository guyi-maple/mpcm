package onestask

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"mpcm/internal/output"
	"strings"
)

func workflowCommand(ctx context.Context, args []string, settings map[string]string, out io.Writer) error {
	if len(args) == 0 || args[0] == "--help" || args[0] == "-h" {
		_, err := fmt.Fprintln(out, "Usage: mpcm provider task ones workflow show|set-status|set-route|set-transition [options]\n  show        Show semantic status steps and configured routes\n  set-status  Map a workflow step to a project status name\n  set-route   Configure ordered intermediate status names\n  set-transition  Select a subtask transition by unified target state")
		return err
	}
	cfg, err := ParseWorkflowConfig(settings["workflow_config"])
	if err != nil {
		return err
	}
	switch args[0] {
	case "show":
		if len(args) != 1 {
			return errors.New("workflow show takes no arguments")
		}
		p := Provider{Workflow: cfg}
		steps := []map[string]string{}
		for _, key := range []string{"planning", "design", "approved", "development", "development_done"} {
			steps = append(steps, map[string]string{"step": key, "description": workflowDescriptions[key], "default": workflowDefaults[key], "name": p.workflowName(key)})
		}
		return output.Write(out, output.JSON(ctx), map[string]any{"steps": steps, "routes": cfg.Routes, "transitions": cfg.Transitions, "default_route": WorkflowRoute{From: p.workflowName("planning"), To: p.workflowName("approved"), Via: []string{p.workflowName("design")}}})
	case "set-status":
		fs := flag.NewFlagSet("workflow set-status", flag.ContinueOnError)
		fs.SetOutput(out)
		step := fs.String("step", "", "semantic step: planning, design, approved, development, development_done (required)")
		name := fs.String("name", "", "project status name (required)")
		if err = fs.Parse(args[1:]); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				return nil
			}
			return err
		}
		if fs.NArg() != 0 || *step == "" || strings.TrimSpace(*name) == "" {
			return errors.New("workflow set-status requires --step and --name")
		}
		if cfg.Names == nil {
			cfg.Names = map[string]string{}
		}
		cfg.Names[*step] = *name
	case "set-transition":
		fs := flag.NewFlagSet("workflow set-transition", flag.ContinueOnError)
		fs.SetOutput(out)
		state := fs.String("state", "", "unified target doing|done")
		id := fs.String("id", "", "ONES workflow ID")
		if err = fs.Parse(args[1:]); err != nil {
			return err
		}
		if fs.NArg() != 0 || (*state != "doing" && *state != "done") || strings.TrimSpace(*id) == "" {
			return errors.New("set-transition requires --state doing|done and --id ID")
		}
		if cfg.Transitions == nil {
			cfg.Transitions = map[string]string{}
		}
		cfg.Transitions[*state] = *id
	case "set-route":
		fs := flag.NewFlagSet("workflow set-route", flag.ContinueOnError)
		fs.SetOutput(out)
		from := fs.String("from", "", "source project status name (required)")
		to := fs.String("to", "", "target project status name (required)")
		var via repeatedStatuses
		fs.Var(&via, "via", "intermediate status name, repeat in execution order")
		if err = fs.Parse(args[1:]); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				return nil
			}
			return err
		}
		if fs.NArg() != 0 || *from == "" || *to == "" {
			return errors.New("workflow set-route requires --from and --to")
		}
		next := []WorkflowRoute{}
		for _, r := range cfg.Routes {
			if r.From != *from || r.To != *to {
				next = append(next, r)
			}
		}
		cfg.Routes = append(next, WorkflowRoute{From: *from, To: *to, Via: via})
	default:
		return fmt.Errorf("unknown workflow command %q", args[0])
	}
	raw, err := json.Marshal(cfg)
	if err != nil {
		return err
	}
	if _, err = ParseWorkflowConfig(string(raw)); err != nil {
		return err
	}
	settings["workflow_config"] = string(raw)
	return output.Write(out, output.JSON(ctx), map[string]any{"status": "updated", "workflow": cfg})
}

type repeatedStatuses []string

func (r *repeatedStatuses) String() string { return strings.Join(*r, ",") }
func (r *repeatedStatuses) Set(value string) error {
	if strings.TrimSpace(value) == "" {
		return errors.New("--via cannot be empty")
	}
	*r = append(*r, value)
	return nil
}
