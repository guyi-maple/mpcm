// Package cli 将 Shell 命令映射到后端无关的应用服务。
package cli

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"mpcm/internal/core"
	"mpcm/internal/output"
	"mpcm/internal/providerconfig"
)

const Version = "0.2.0-dev"

func Execute(args []string, out, errOut io.Writer) int {
	return ExecuteWithService(args, os.Stdin, out, errOut, core.Service{})
}
func ExecuteWithService(args []string, in io.Reader, out, errOut io.Writer, s core.Service) int {
	root := &cobra.Command{Use: "mpcm", Short: "Design and task workflow", Long: "Manage iterations, designs and tasks using configurable providers. Tasks default to YAML, coordination uses the current Git repository when available, and storage uses local files. Use mpcm provider to inspect or change these settings, --iteration to select a scope, and mpcm completion to enable shell completion.", SilenceErrors: true, SilenceUsage: true}
	root.SetArgs(args)
	root.SetIn(in)
	root.SetOut(out)
	root.SetErr(errOut)
	var iterationID string
	var jsonMode bool
	var iterationTasks core.IterationTaskStore
	var iterationRoot core.StorageProvider
	root.PersistentFlags().BoolVar(&jsonMode, "formt-json", false, "output JSON instead of terminal text")
	root.PersistentFlags().StringVar(&iterationID, "iteration", "", "current iteration for task creation, design and references")
	root.PersistentPreRunE = func(c *cobra.Command, args []string) error {
		c.SetContext(output.WithJSON(c.Context(), jsonMode))
		if c.Annotations["provider-connect"] == "true" {
			return nil
		}
		cfg, err := providerconfig.Load()
		if err != nil {
			return err
		}
		s, err = cfg.Resolve(s)
		if err != nil {
			return err
		}
		iterationRoot = s.Storage
		iterationTasks, _ = s.Storage.(core.IterationTaskStore)
		scopeIteration := false
		for parent := c.Parent(); parent != nil && parent != root; parent = parent.Parent() {
			if parent.Parent() == root {
				scopeIteration = parent.Name() == "design" || parent.Name() == "task"
				break
			}
		}
		if scopeIteration && iterationID == "" {
			iterationID = cfg.CurrentIteration
		}
		if scopeIteration && iterationID != "" {
			scoped, ok := s.Storage.(core.IterationStorage)
			if !ok {
				return fmt.Errorf("storage provider does not support iterations")
			}
			s.Storage, err = scoped.IterationDesignStore(c.Context(), iterationID)
			if err != nil {
				return err
			}
		}
		return nil
	}
	providers := &cobra.Command{Use: "provider", Short: "Configure providers"}
	root.AddCommand(providers)
	for _, kind := range []string{"task", "coordination", "storage"} {
		kind := kind
		group := &cobra.Command{Use: kind + " [command]", Short: "Connect and inspect the " + kind + " provider", ValidArgsFunction: providerCompletion(kind), DisableFlagParsing: true, Annotations: map[string]string{"provider-connect": "true"}, RunE: func(c *cobra.Command, args []string) error {
			// Provider 子命令自行解析参数，提取统一输出开关。
			filtered := make([]string, 0, len(args))
			for _, arg := range args {
				switch arg {
				case "--formt-json", "--formt-json=true":
					jsonMode = true
				case "--formt-json=false":
					jsonMode = false
				default:
					filtered = append(filtered, arg)
				}
			}
			args = filtered
			c.SetContext(output.WithJSON(c.Context(), jsonMode))
			if len(args) > 0 && args[0] == "connect" {
				if len(args) < 2 {
					return fmt.Errorf("usage: mpcm provider %s connect NAME [provider options]", kind)
				}
				if args[1] == "--help" || args[1] == "-h" {
					_, err := fmt.Fprintf(out, "Usage: mpcm provider %s connect NAME [provider options]\nAvailable providers: %s\nRun mpcm provider %s connect NAME --help for options.\n", kind, strings.Join(providerNames(kind), ", "), kind)
					return err
				}
				for _, arg := range args[2:] {
					if (arg == "--help" || arg == "-h") && providerConnectHelp(out, kind, args[1]) {
						return nil
					}
				}
				if jsonMode && (args[1] == "yaml" || args[1] == "file") {
					hasPath := false
					for i, arg := range args[2:] {
						if strings.HasPrefix(arg, "--path=") && strings.TrimSpace(strings.TrimPrefix(arg, "--path=")) != "" {
							hasPath = true
						}
						if arg == "--path" && i+3 < len(args) && strings.TrimSpace(args[i+3]) != "" {
							hasPath = true
						}
					}
					if !hasPath {
						return fmt.Errorf("--path is required with --formt-json to avoid interactive prompts")
					}
				}
				if err := providerconfig.Connect(c.Context(), kind, args[1], args[2:], in, out); err != nil {
					if errors.Is(err, flag.ErrHelp) {
						return nil
					}
					return err
				}
				if jsonMode {
					return output.Write(out, true, map[string]string{"kind": kind, "provider": args[1], "status": "connected"})
				}
				_, err := fmt.Fprintf(out, "%s provider connected: %s\n", kind, args[1])
				return err
			}
			if len(args) == 0 || (len(args) == 1 && (args[0] == "--help" || args[0] == "-h")) {
				fmt.Fprintf(out, "Usage: mpcm provider %s connect NAME [provider options]\nAvailable providers: %s\nProvider commands depend on the selected provider. Use connect NAME --help for options.\nOptions: --formt-json outputs JSON instead of terminal text.\n", kind, strings.Join(providerNames(kind), ", "))
				if kind == "task" {
					fmt.Fprintln(out, "Default: yaml, using tasks.yaml next to the provider configuration (.mpcm/providers.yaml unless MPCM_CONFIG is set).")
					fmt.Fprintln(out, "Commands: info; check (self-check); ones (ONES-specific commands, including ones project search). Run mpcm provider task ones --help.")
				} else {
					fmt.Fprintln(out, "Commands: info")
				}
				// 已连接的通用 info 仍显示后端提供的简要帮助。
				if kind != "task" {
					_ = providerconfig.Command(c.Context(), kind, []string{"--help"}, in, out)
				} else if cfg, err := providerconfig.Load(); err == nil && cfg.Task.Name == "yaml" {
					_ = providerconfig.Command(c.Context(), kind, []string{"--help"}, in, out)
				}
				return nil
			}
			if kind == "task" && len(args) > 0 && args[0] == "check" && !(len(args) == 2 && (args[1] == "--help" || args[1] == "-h")) {
				fs := flag.NewFlagSet("task check", flag.ContinueOnError)
				fs.SetOutput(errOut)
				requirement := fs.String("requirement", "", "ONES requirement ID for checking its current executable workflows")
				if err := fs.Parse(args[1:]); err != nil {
					return err
				}
				if fs.NArg() != 0 {
					return fmt.Errorf("task check takes no positional arguments")
				}
				cfg, err := providerconfig.Load()
				if err != nil {
					return err
				}
				s, err = cfg.Resolve(s)
				if err != nil {
					return err
				}
				if s.Tasks == nil {
					return core.ErrNotConfigured
				}
				var report core.TaskProviderCheck
				if *requirement != "" {
					checker, ok := s.Tasks.(interface {
						SelfCheckRequirement(context.Context, string) (core.TaskProviderCheck, error)
					})
					if !ok {
						return fmt.Errorf("--requirement requires ONES task provider")
					}
					report, err = checker.SelfCheckRequirement(c.Context(), *requirement)
				} else {
					report, err = s.Tasks.SelfCheck(c.Context())
				}
				if err != nil {
					return err
				}
				if err = output.Write(out, jsonMode, report); err != nil {
					return err
				}
				if len(report.Issues) > 0 {
					return fmt.Errorf("task provider self-check found %d issue(s)", len(report.Issues))
				}
				return nil
			}
			if kind == "task" && len(args) > 0 && args[0] == "ones" {
				sub := args[1:]
				if len(sub) == 0 || (len(sub) == 1 && (sub[0] == "--help" || sub[0] == "-h")) {
					_, err := fmt.Fprintln(out, "Usage: mpcm provider task ones COMMAND [options]\n\nONES commands:\n  info             Show ONES configuration\n  project search   Search projects by name\n  issue-type list  List project work item types\n  iteration list   List project iterations\n  iteration search Search project iterations by name\n  requirement list List iteration requirements\n  requirement approve Approve all iteration requirements\n  requirement reconcile Recheck and complete a requirement\n  task create      Create subtask under requirement\n  workflow         Show or configure requirement workflow\n  status list      List project status IDs\n  status mappings  Show configured status mappings\n\nOptions:\n      --formt-json  Output JSON instead of terminal text")
					return err
				}
				if providerHelp(out, kind, args) {
					return nil
				}
				if len(sub) >= 2 && ((sub[0] == "task" && sub[1] == "create") || (sub[0] == "requirement" && (sub[1] == "approve" || sub[1] == "reconcile"))) {
					cfg, err := providerconfig.Load()
					if err != nil {
						return err
					}
					return guardONESCreate(c.Context(), cfg, s, sub, func() error { return providerconfig.CommandNamed(c.Context(), kind, "ones", sub, in, out) })
				}
				return providerconfig.CommandNamed(c.Context(), kind, "ones", sub, in, out)
			}
			if kind == "task" && len(args) > 0 && args[0] != "info" && args[0] != "check" {
				return fmt.Errorf("unknown task provider command %q; ONES-specific commands use mpcm provider task ones", args[0])
			}
			if providerHelp(out, kind, args) {
				return nil
			}
			return providerconfig.Command(c.Context(), kind, args, in, out)
		}}
		providers.AddCommand(group)
	}
	missingCoordination := func() error {
		return fmt.Errorf("%w: coordination provider; current directory is not a Git repository; run 'mpcm provider coordination connect git --path REPO'", core.ErrNotConfigured)
	}
	guardWrite := func(cmd *cobra.Command, explicitIteration bool) {
		run := cmd.RunE
		cmd.RunE = func(c *cobra.Command, args []string) error {
			id := iterationID
			if explicitIteration {
				id = args[0]
			}
			if id == "" {
				return fmt.Errorf("no current iteration; use mpcm iteration current ID")
			}
			phases, ok := iterationRoot.(core.IterationArchiveStateStore)
			if !ok {
				return core.ErrNotConfigured
			}
			if s.Coordination == nil {
				return missingCoordination()
			}
			return core.WithIterationLock(c.Context(), s.Coordination, id, c.CommandPath(), core.IterationLockTTL, func() error {
				phase, err := phases.GetArchivePhase(c.Context(), id)
				if err != nil {
					return core.NotApplied(err)
				}
				if phase != "" {
					return core.NotApplied(fmt.Errorf("iteration %q is frozen for archival (%s)", id, phase))
				}
				return run(c, args)
			})
		}
	}
	// When an iteration is selected, reject task operations outside its membership.
	requireIterationTask := func(c *cobra.Command, id string) error {
		if iterationID == "" {
			return nil
		}
		if iterationTasks == nil || s.TaskNamespace == "" {
			return core.ErrNotConfigured
		}
		ids, err := iterationTasks.ListIterationTasks(c.Context(), iterationID, s.TaskNamespace)
		if err != nil {
			return err
		}
		for _, candidate := range ids {
			if candidate == id {
				return nil
			}
		}
		return fmt.Errorf("task %q does not belong to iteration %q", id, iterationID)
	}
	// 长文本从文件或标准输入读取，短参数由 Shell 直接传递。
	read := func(path string) (string, error) {
		if path == "-" {
			b, e := io.ReadAll(in)
			return string(b), e
		}
		b, e := os.ReadFile(path)
		return string(b), e
	}
	printTask := func(t core.Task) error {
		if jsonMode {
			return output.Write(out, true, t)
		}
		_, e := fmt.Fprintf(out, "id: %s\ntitle: %s\nstatus: %s\n", t.ID, t.Title, t.Status)
		if e != nil {
			return e
		}
		if t.ParentID != "" {
			if _, e = fmt.Fprintf(out, "parent: %s\n", t.ParentID); e != nil {
				return e
			}
		}
		if t.ProviderStatus != "" {
			if _, e = fmt.Fprintf(out, "provider-status: %s\n", t.ProviderStatus); e != nil {
				return e
			}
		}
		_, e = fmt.Fprintf(out, "version: %s\ndesign-refs: %s\ndescription:\n%s\n", t.Version, strings.Join(t.DesignRefs, ", "), t.Description)
		return e
	}
	printCascade := func(t core.Task, result cascadeResult) error {
		if jsonMode {
			return output.Write(out, true, struct {
				core.Task
				AutoCompleted []core.Task      `json:"auto_completed,omitempty"`
				Recovery      *cascadeRecovery `json:"recovery,omitempty"`
			}{t, result.Completed, result.Recovery})
		}
		if err := printTask(t); err != nil {
			return err
		}
		for _, parent := range result.Completed {
			if _, err := fmt.Fprintf(out, "automatically completed parent: %s\n", parent.ID); err != nil {
				return err
			}
		}
		if result.Recovery != nil {
			return output.Write(out, false, result.Recovery)
		}
		return nil
	}
	root.AddCommand(&cobra.Command{Use: "version", Args: cobra.NoArgs, RunE: func(*cobra.Command, []string) error {
		if jsonMode {
			return output.Write(out, true, map[string]string{"version": Version})
		}
		_, e := fmt.Fprintln(out, Version)
		return e
	}})
	iteration := &cobra.Command{Use: "iteration", Short: "Manage iterations"}
	root.AddCommand(iteration)
	var iterationName string
	createIteration := &cobra.Command{Use: "create ID", Args: cobra.ExactArgs(1), RunE: func(c *cobra.Command, a []string) error {
		store, ok := s.Storage.(core.IterationStore)
		if !ok {
			return core.ErrNotConfigured
		}
		if strings.TrimSpace(iterationName) == "" {
			return fmt.Errorf("--name is required")
		}
		if err := store.CreateIteration(c.Context(), core.Iteration{ID: a[0], Name: iterationName, State: "active"}); err != nil {
			return err
		}
		_, err := writeMessage(out, jsonMode, "iteration created")
		return err
	}}
	createIteration.Flags().StringVar(&iterationName, "name", "", "iteration name")
	iteration.AddCommand(createIteration)
	var providerIteration string
	bind := &cobra.Command{Use: "bind ID", Short: "Bind an iteration to the selected task provider", Args: cobra.ExactArgs(1), RunE: func(c *cobra.Command, a []string) error {
		store, ok := iterationRoot.(core.IterationBindingStore)
		if !ok || s.TaskNamespace == "" {
			return core.NotApplied(core.ErrNotConfigured)
		}
		if strings.TrimSpace(providerIteration) == "" {
			return core.NotApplied(fmt.Errorf("--provider-iteration is required"))
		}
		if err := store.BindProviderIteration(c.Context(), a[0], s.TaskNamespace, core.ProviderIteration{ID: providerIteration}); err != nil {
			return err
		}
		_, err := writeMessage(out, jsonMode, "provider iteration bound")
		return core.NotApplied(err)
	}}
	bind.Flags().StringVar(&providerIteration, "provider-iteration", "", "remote task provider iteration ID (required)")
	guardWrite(bind, true)
	iteration.AddCommand(bind)
	iteration.AddCommand(&cobra.Command{Use: "binding ID", Short: "Show the selected task provider iteration binding", Args: cobra.ExactArgs(1), RunE: func(c *cobra.Command, a []string) error {
		store, ok := iterationRoot.(core.IterationBindingStore)
		if !ok || s.TaskNamespace == "" {
			return core.ErrNotConfigured
		}
		binding, found, err := store.GetProviderIteration(c.Context(), a[0], s.TaskNamespace)
		if err != nil {
			return err
		}
		if !found {
			return fmt.Errorf("no provider iteration binding for %q", a[0])
		}
		return output.Write(out, jsonMode, binding)
	}})

	iteration.AddCommand(&cobra.Command{Use: "current ID", Args: cobra.ExactArgs(1), RunE: func(c *cobra.Command, a []string) error {
		scoped, ok := s.Storage.(core.IterationStorage)
		if !ok {
			return core.ErrNotConfigured
		}
		if _, err := scoped.IterationDesignStore(c.Context(), a[0]); err != nil {
			return err
		}
		if err := providerconfig.SetCurrentIteration(a[0]); err != nil {
			return err
		}
		if jsonMode {
			return output.Write(out, true, map[string]string{"iteration": a[0]})
		}
		_, err := fmt.Fprintf(out, "current iteration: %s\n", a[0])
		return err
	}})
	iteration.AddCommand(&cobra.Command{Use: "list", Args: cobra.NoArgs, RunE: func(c *cobra.Command, _ []string) error {
		store, ok := s.Storage.(core.IterationStore)
		if !ok {
			return core.ErrNotConfigured
		}
		items, err := store.ListIterations(c.Context())
		if err != nil {
			return err
		}
		if jsonMode {
			return output.Write(out, true, items)
		}
		for _, v := range items {
			if _, err = fmt.Fprintf(out, "%s\t%s\t%s\n", v.ID, v.State, strconv.Quote(v.Name)); err != nil {
				return err
			}
		}
		return nil
	}})
	addTask := &cobra.Command{Use: "add-task ITERATION TASK", Args: cobra.ExactArgs(2), RunE: func(c *cobra.Command, a []string) error {
		if iterationTasks == nil || s.TaskNamespace == "" {
			return core.NotApplied(core.ErrNotConfigured)
		}
		existing, err := s.Get(c.Context(), a[1])
		if err != nil {
			return core.NotApplied(err)
		}
		if existing.ParentID != "" {
			ids, err := iterationTasks.ListIterationTasks(c.Context(), a[0], s.TaskNamespace)
			if err != nil {
				return core.NotApplied(err)
			}
			found := false
			for _, id := range ids {
				if id == existing.ParentID {
					found = true
					break
				}
			}
			if !found {
				return core.NotApplied(fmt.Errorf("parent task %q must be associated with iteration %q first", existing.ParentID, a[0]))
			}
		}
		if err := iterationTasks.AddIterationTask(c.Context(), a[0], s.TaskNamespace, a[1]); err != nil {
			return err
		}
		_, err = writeMessage(out, jsonMode, "task associated")
		return core.NotApplied(err)
	}}
	guardWrite(addTask, true)
	iteration.AddCommand(addTask)
	archive := &cobra.Command{Use: "archive", Short: "Archive an iteration and inspect its progress"}
	iteration.AddCommand(archive)
	addArchiveCommands(archive, &s, out, &jsonMode)
	archive.AddCommand(&cobra.Command{Use: "status ID", Args: cobra.ExactArgs(1), RunE: func(c *cobra.Command, a []string) error {
		store, ok := s.Storage.(core.IterationArchiveStateStore)
		if !ok {
			return core.ErrNotConfigured
		}
		phase, err := store.GetArchivePhase(c.Context(), a[0])
		if err != nil {
			return err
		}
		if phase == "" {
			phase = "not_started"
		}
		if jsonMode {
			return output.Write(out, true, map[string]core.ArchivePhase{"phase": phase})
		}
		if phase == "not_started" {
			_, err = fmt.Fprintln(out, "not_started")
		} else {
			_, err = fmt.Fprintln(out, phase)
		}
		return err
	}})
	archive.AddCommand(&cobra.Command{Use: "check ID", Args: cobra.ExactArgs(1), RunE: func(c *cobra.Command, a []string) error {
		if iterationTasks == nil || s.TaskNamespace == "" {
			return core.ErrNotConfigured
		}
		completion, ok := s.Tasks.(core.TaskCompletionProvider)
		if !ok {
			return fmt.Errorf("task provider does not support completion checks")
		}
		ids, err := iterationTasks.ListIterationTasks(c.Context(), a[0], s.TaskNamespace)
		if err != nil {
			return err
		}
		if err = core.CheckIterationTasksComplete(c.Context(), completion, ids); err != nil {
			return err
		}
		if jsonMode {
			return output.Write(out, true, map[string]any{"complete": true, "task_count": len(ids), "archived": false})
		}
		_, err = fmt.Fprintf(out, "all %d tasks are complete; archive has not been performed\n", len(ids))
		return err
	}})
	design := &cobra.Command{Use: "design", Short: "Read or replace design"}
	root.AddCommand(design)
	design.AddCommand(&cobra.Command{Use: "get", Args: cobra.NoArgs, RunE: func(c *cobra.Command, _ []string) error {
		d, e := s.Design(c.Context())
		if e != nil {
			return e
		}
		if jsonMode {
			return output.Write(out, true, d)
		}
		if _, e = fmt.Fprintf(out, "# Overview\n\n%s\n", d.Overview); e != nil {
			return e
		}
		keys := make([]string, 0, len(d.Sections))
		for k := range d.Sections {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			if _, e = fmt.Fprintf(out, "\n# Section: %s\n\n%s\n", k, d.Sections[k]); e != nil {
				return e
			}
		}
		return nil
	}})
	var overview string
	var sectionFiles []string
	put := &cobra.Command{Use: "put", Short: "Replace design from plain text files; - reads stdin", Args: cobra.NoArgs, RunE: func(c *cobra.Command, _ []string) error {
		if overview == "" {
			return core.NotApplied(fmt.Errorf("--overview is required"))
		}
		d := core.Design{Sections: map[string]string{}}
		var e error
		d.Overview, e = read(overview)
		if e != nil {
			return core.NotApplied(e)
		}
		stdinUsed := overview == "-"
		for _, item := range sectionFiles {
			id, path, ok := strings.Cut(item, "=")
			if !ok || id == "" || path == "" {
				return core.NotApplied(fmt.Errorf("section must be ID=FILE"))
			}
			if _, exists := d.Sections[id]; exists {
				return core.NotApplied(fmt.Errorf("duplicate section %q", id))
			}
			if path == "-" && stdinUsed {
				return core.NotApplied(fmt.Errorf("stdin can only be used once"))
			}
			stdinUsed = stdinUsed || path == "-"
			d.Sections[id], e = read(path)
			if e != nil {
				return core.NotApplied(e)
			}
		}
		if e = s.SaveDesign(c.Context(), d); e != nil {
			return e
		}
		_, e = writeMessage(out, jsonMode, "design saved")
		return core.NotApplied(e)
	}}
	put.Flags().StringVar(&overview, "overview", "", "overview file, or - for stdin")
	put.Flags().StringArrayVar(&sectionFiles, "section", nil, "section ID=FILE, repeatable")
	guardWrite(put, false)
	design.AddCommand(put)
	task := &cobra.Command{Use: "task", Short: "Manage tasks"}
	root.AddCommand(task)
	listIterationTasks := func(c *cobra.Command) ([]core.Task, error) {
		if iterationID == "" {
			return s.List(c.Context())
		}
		if iterationTasks == nil {
			return nil, core.ErrNotConfigured
		}
		ids, err := iterationTasks.ListIterationTasks(c.Context(), iterationID, s.TaskNamespace)
		if err != nil {
			return nil, err
		}
		tasks := make([]core.Task, 0, len(ids))
		for _, id := range ids {
			v, err := s.Get(c.Context(), id)
			if err != nil {
				return nil, err
			}
			tasks = append(tasks, v)
		}
		return tasks, nil
	}
	syncCmd := &cobra.Command{Use: "sync", Short: "Import tasks from the selected provider iteration", Args: cobra.NoArgs, RunE: func(c *cobra.Command, _ []string) error {
		if iterationID == "" {
			return core.NotApplied(fmt.Errorf("no current iteration; use mpcm iteration current ID"))
		}
		provider, ok := s.Tasks.(core.IterationTaskSyncProvider)
		if !ok {
			return core.NotApplied(fmt.Errorf("task provider does not support iteration sync"))
		}
		bindings, ok := iterationRoot.(core.IterationBindingStore)
		if !ok || iterationTasks == nil || s.TaskNamespace == "" {
			return core.NotApplied(core.ErrNotConfigured)
		}
		binding, found, err := bindings.GetProviderIteration(c.Context(), iterationID, s.TaskNamespace)
		if err != nil {
			return core.NotApplied(err)
		}
		if !found {
			return core.NotApplied(fmt.Errorf("no task provider iteration binding for %q", iterationID))
		}
		tasks, err := provider.ListInIteration(c.Context(), binding)
		if err != nil {
			return core.NotApplied(err)
		}
		count := 0
		for _, t := range tasks {
			if err = iterationTasks.AddIterationTask(c.Context(), iterationID, s.TaskNamespace, t.ID); err != nil {
				if count > 0 {
					return fmt.Errorf("sync stopped after %d tasks; task %q could not be associated: %v", count, t.ID, err)
				}
				return fmt.Errorf("sync could not associate task %q: %w", t.ID, err)
			}
			count++
		}
		if jsonMode {
			return output.Write(out, true, map[string]any{"iteration": iterationID, "task_count": count})
		}
		_, err = fmt.Fprintf(out, "synchronized %d tasks\n", count)
		return err
	}}
	guardWrite(syncCmd, false)
	task.AddCommand(syncCmd)
	task.AddCommand(&cobra.Command{Use: "list", Short: "List tasks", Args: cobra.NoArgs, RunE: func(c *cobra.Command, _ []string) error {
		tasks, err := listIterationTasks(c)
		if err != nil {
			return err
		}
		if jsonMode {
			return output.Write(out, true, tasks)
		}
		for _, t := range tasks {
			if _, err = fmt.Fprintf(out, "%s\t%s\t%s\t%s\n", t.ID, t.Status, t.Version, strconv.Quote(t.Title)); err != nil {
				return err
			}
		}
		return nil
	}})
	task.AddCommand(&cobra.Command{Use: "children ID", Short: "List direct child tasks", Args: cobra.ExactArgs(1), RunE: func(c *cobra.Command, a []string) error {
		if err := requireIterationTask(c, a[0]); err != nil {
			return err
		}
		if _, err := s.Get(c.Context(), a[0]); err != nil {
			return err
		}
		tasks, err := listIterationTasks(c)
		if err != nil {
			return err
		}
		if jsonMode {
			children := []core.Task{}
			for _, t := range tasks {
				if t.ParentID == a[0] {
					children = append(children, t)
				}
			}
			return output.Write(out, true, children)
		}
		return printChildren(out, tasks, a[0])
	}})
	task.AddCommand(&cobra.Command{Use: "tree [ID]", Short: "Show task hierarchy", Args: cobra.MaximumNArgs(1), RunE: func(c *cobra.Command, a []string) error {
		if len(a) > 0 {
			if err := requireIterationTask(c, a[0]); err != nil {
				return err
			}
			if _, err := s.Get(c.Context(), a[0]); err != nil {
				return err
			}
		}
		tasks, err := listIterationTasks(c)
		if err != nil {
			return err
		}
		id := ""
		if len(a) > 0 {
			id = a[0]
		}
		if jsonMode {
			if err := printTaskTree(io.Discard, tasks, id); err != nil {
				return err
			}
			return output.Write(out, true, taskTreeJSON(tasks, id))
		}
		return printTaskTree(out, tasks, id)
	}})

	task.AddCommand(&cobra.Command{Use: "get ID", Args: cobra.ExactArgs(1), RunE: func(c *cobra.Command, a []string) error {
		if err := requireIterationTask(c, a[0]); err != nil {
			return err
		}
		v, e := s.Get(c.Context(), a[0])
		if e != nil {
			return e
		}
		return core.NotApplied(printTask(v))
	}})
	task.AddCommand(&cobra.Command{Use: "context ID", Args: cobra.ExactArgs(1), RunE: func(c *cobra.Command, a []string) error {
		if err := requireIterationTask(c, a[0]); err != nil {
			return err
		}
		v, e := s.Context(c.Context(), a[0])
		if e != nil {
			return e
		}
		if jsonMode {
			return output.Write(out, true, v)
		}
		if e = printTask(v.Task); e != nil {
			return e
		}
		if _, e = fmt.Fprintf(out, "\n# Overview\n\n%s\n", v.Overview); e != nil {
			return e
		}
		keys := make([]string, 0, len(v.Details))
		for k := range v.Details {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			if _, e = fmt.Fprintf(out, "\n# Section: %s\n\n%s\n", k, v.Details[k]); e != nil {
				return e
			}
		}
		return nil
	}})
	var title, description, descriptionFile, parentID string
	create := &cobra.Command{Use: "create", Short: "Create a task with a text or file description", Args: cobra.NoArgs, RunE: func(c *cobra.Command, _ []string) error {
		if iterationID == "" {
			return core.NotApplied(fmt.Errorf("no current iteration; use mpcm iteration current ID"))
		}
		if iterationTasks == nil || s.TaskNamespace == "" {
			return core.NotApplied(core.ErrNotConfigured)
		}
		if c.Flags().Changed("description") && c.Flags().Changed("description-file") {
			return core.NotApplied(fmt.Errorf("--description and --description-file cannot be used together"))
		}
		d := description
		var e error
		if c.Flags().Changed("description-file") {
			if descriptionFile == "" {
				return core.NotApplied(fmt.Errorf("--description-file requires a file path or - for stdin"))
			}
			d, e = read(descriptionFile)
			if e != nil {
				return core.NotApplied(e)
			}
		}
		var v core.Task
		actualParent := parentID
		if strings.TrimSpace(title) == "" {
			return core.NotApplied(fmt.Errorf("--title is required"))
		}
		if parentID != "" {
			if err := requireIterationTask(c, parentID); err != nil {
				return core.NotApplied(err)
			}
			if _, err := s.Get(c.Context(), parentID); err != nil {
				return core.NotApplied(fmt.Errorf("parent task: %w", err))
			}
		}
		if provider, ok := s.Tasks.(core.IterationTaskProvider); ok {
			store, ok := iterationRoot.(core.IterationBindingStore)
			if !ok {
				return core.NotApplied(core.ErrNotConfigured)
			}
			binding, found, err := store.GetProviderIteration(c.Context(), iterationID, s.TaskNamespace)
			if err != nil {
				return core.NotApplied(err)
			}
			if !found {
				return core.NotApplied(fmt.Errorf("no task provider iteration binding for %q; use mpcm iteration bind %s --provider-iteration ID", iterationID, iterationID))
			}
			if actualParent == "" {
				if carrierProvider, ok := s.Tasks.(core.IterationCarrierProvider); ok {
					carriers, ok := iterationRoot.(core.IterationCarrierStore)
					if !ok {
						return core.NotApplied(fmt.Errorf("storage provider does not support iteration carriers"))
					}
					carrier, found, err := carriers.GetIterationCarrier(c.Context(), iterationID, s.TaskNamespace)
					if err != nil {
						return core.NotApplied(err)
					}
					if !found {
						iterations, ok := iterationRoot.(core.IterationStore)
						if !ok {
							return core.NotApplied(core.ErrNotConfigured)
						}
						items, err := iterations.ListIterations(c.Context())
						if err != nil {
							return core.NotApplied(err)
						}
						name := ""
						for _, item := range items {
							if item.ID == iterationID {
								name = item.Name
								break
							}
						}
						if name == "" {
							return core.NotApplied(fmt.Errorf("iteration %q not found", iterationID))
						}
						carrier, err = carrierProvider.CreateCarrierRequirement(c.Context(), binding, name)
						if err != nil {
							return err
						}
						if err = carriers.PutIterationCarrier(c.Context(), iterationID, s.TaskNamespace, carrier); err != nil {
							return fmt.Errorf("ONES carrier requirement %q was created but could not be saved; reconcile before retrying: %w", carrier, err)
						}
						if status, ok := s.Tasks.(core.RequirementStatusProvider); ok {
							if err = status.ApproveCarrierRequirement(c.Context(), carrier); err != nil {
								return fmt.Errorf("carrier requirement %q saved but approval failed; reconcile its status before retrying: %w", carrier, err)
							}
						}
					} else if status, ok := s.Tasks.(core.RequirementStatusProvider); ok {
						if err = status.CheckCarrierRequirement(c.Context(), carrier); err != nil {
							return core.NotApplied(err)
						}
					}
					actualParent = carrier
				}
			}
			v, e = provider.CreateInIteration(c.Context(), core.Task{Title: title, Description: d, ParentID: actualParent}, binding)
		} else {
			v, e = s.Create(c.Context(), core.Task{Title: title, Description: d, ParentID: parentID})
		}
		if e != nil {
			return e
		}
		if v.ParentID != actualParent {
			return fmt.Errorf("task %q was created but its parent is %q instead of %q; reconcile before retrying", v.ID, v.ParentID, actualParent)
		}
		if e = iterationTasks.AddIterationTask(c.Context(), iterationID, s.TaskNamespace, v.ID); e != nil {
			// Creation succeeded, so surface the task ID for reconciliation.
			return fmt.Errorf("task %q was created but could not be associated with iteration %q: %v; use iteration add-task to recover", v.ID, iterationID, e)
		}
		return core.NotApplied(printTask(v))
	}}
	create.Flags().StringVar(&title, "title", "", "task title")
	create.Flags().StringVar(&parentID, "parent", "", "parent task ID in the selected iteration")
	create.Flags().StringVar(&description, "description", "", "task description text")
	create.Flags().StringVar(&descriptionFile, "description-file", "", "description file, or - for stdin")
	guardWrite(create, false)
	task.AddCommand(create)
	var version, credential string
	var fence uint64
	var refs []string
	ref := &cobra.Command{Use: "refs ID", Args: cobra.ExactArgs(1), RunE: func(c *cobra.Command, a []string) error {
		if err := requireIterationTask(c, a[0]); err != nil {
			return core.NotApplied(err)
		}
		v, e := s.SetRefs(c.Context(), a[0], version, refs, credential, fence)
		if e != nil {
			return e
		}
		return core.NotApplied(printTask(v))
	}}
	ref.Flags().StringVar(&credential, "credential", "", "lease credential")
	ref.Flags().Uint64Var(&fence, "fence", 0, "lease fencing token")
	ref.Flags().StringVar(&version, "version", "", "expected task version")
	ref.Flags().StringArrayVar(&refs, "ref", nil, "design section ID, repeatable")
	guardWrite(ref, false)
	task.AddCommand(ref)
	var actor, expected, from, to, workflowID, parentWorkflowID string
	tr := &cobra.Command{Use: "transition ID", Short: "Change task status under a lease", Args: cobra.ExactArgs(1), RunE: func(c *cobra.Command, a []string) error {
		if err := requireIterationTask(c, a[0]); err != nil {
			return core.NotApplied(err)
		}
		if workflowID != "" || parentWorkflowID != "" {
			if _, ok := s.Tasks.(interface{ SupportsWorkflowSelection() }); !ok {
				return core.NotApplied(fmt.Errorf("ONES workflow selection requires ONES task provider"))
			}
		}
		v, e := s.Transition(c.Context(), core.Transition{TaskID: a[0], ExpectedVersion: expected, Actor: actor, From: from, To: to, WorkflowID: workflowID}, credential, fence)
		if e != nil {
			return e
		}
		if v.Status == core.StatusDone {
			result, cascadeErr := cascadeParents(c.Context(), s, iterationTasks, iterationID, v, actor, parentWorkflowID)
			printErr := printCascade(v, result)
			if cascadeErr != nil {
				return errors.Join(fmt.Errorf("task %q completed; automatic parent completion stopped; use task cascade %s --actor %s after reconciliation: %w", v.ID, v.ID, actor, cascadeErr), printErr)
			}
			return core.NotApplied(printErr)
		}
		return core.NotApplied(printTask(v))
	}}
	tr.Flags().StringVar(&credential, "credential", "", "lease credential")
	tr.Flags().Uint64Var(&fence, "fence", 0, "lease fencing token")
	tr.Flags().StringVar(&actor, "actor", "", "actor identity")
	tr.Flags().StringVar(&expected, "version", "", "expected version")
	tr.Flags().StringVar(&from, "from", "", "expected unified status: todo, doing, or done")
	tr.Flags().StringVar(&to, "to", "", "target unified status: todo, doing, or done")
	tr.Flags().StringVar(&workflowID, "ones-workflow", "", "explicit ONES workflow ID when multiple workflows match")
	tr.Flags().StringVar(&parentWorkflowID, "parent-ones-workflow", "", "explicit ONES workflow ID for completing parent tasks")
	guardWrite(tr, false)
	task.AddCommand(tr)
	var cascadeActor, cascadeWorkflowID string
	cascade := &cobra.Command{Use: "cascade ID", Short: "Retry automatic completion of parent tasks", Args: cobra.ExactArgs(1), RunE: func(c *cobra.Command, a []string) error {
		if strings.TrimSpace(cascadeActor) == "" {
			return core.NotApplied(errors.New("--actor is required"))
		}
		if cascadeWorkflowID != "" {
			if _, ok := s.Tasks.(interface{ SupportsWorkflowSelection() }); !ok {
				return core.NotApplied(fmt.Errorf("--parent-ones-workflow requires ONES task provider"))
			}
		}
		if err := requireIterationTask(c, a[0]); err != nil {
			return core.NotApplied(err)
		}
		child, err := s.Get(c.Context(), a[0])
		if err != nil {
			return core.NotApplied(err)
		}
		result, cascadeErr := cascadeParents(c.Context(), s, iterationTasks, iterationID, child, cascadeActor, cascadeWorkflowID)
		printErr := printCascade(child, result)
		if cascadeErr != nil {
			return errors.Join(fmt.Errorf("automatic parent completion stopped for task %q: %w", child.ID, cascadeErr), printErr)
		}
		return core.NotApplied(printErr)
	}}
	cascade.Flags().StringVar(&cascadeActor, "actor", "", "actor responsible for automatic parent completion")
	cascade.Flags().StringVar(&cascadeWorkflowID, "parent-ones-workflow", "", "explicit ONES workflow ID for completing parent tasks")
	guardWrite(cascade, false)
	task.AddCommand(cascade)
	lease := &cobra.Command{Use: "lease", Short: "Manage task leases"}
	task.AddCommand(lease)
	lease.AddCommand(&cobra.Command{Use: "get ID", Args: cobra.ExactArgs(1), RunE: func(c *cobra.Command, a []string) error {
		if err := requireIterationTask(c, a[0]); err != nil {
			return err
		}
		if s.Coordination == nil {
			return missingCoordination()
		}
		r, err := s.Coordination.Get(c.Context(), a[0])
		if err != nil {
			return err
		}
		return output.Write(out, jsonMode, r)
	}})
	var session, recoveryActor, reason string
	var confirmed bool
	recoverCmd := &cobra.Command{Use: "recover ID", Short: "Revoke an expired session and start recovery", Args: cobra.ExactArgs(1), RunE: func(c *cobra.Command, a []string) error {
		if err := requireIterationTask(c, a[0]); err != nil {
			return err
		}
		if s.Coordination == nil {
			return missingCoordination()
		}
		if !confirmed {
			return fmt.Errorf("--confirm-stopped is required after verifying the agent has stopped")
		}
		r, err := s.Coordination.BeginRecovery(c.Context(), a[0], session, recoveryActor, reason)
		if err != nil {
			return err
		}
		return output.Write(out, jsonMode, r)
	}}
	recoverCmd.Flags().StringVar(&session, "session", "", "expected expired session ID")
	recoverCmd.Flags().StringVar(&recoveryActor, "actor", "", "authorizing user")
	recoverCmd.Flags().StringVar(&reason, "reason", "", "reason for recovery")
	recoverCmd.Flags().BoolVar(&confirmed, "confirm-stopped", false, "confirm the previous agent has stopped")
	lease.AddCommand(recoverCmd)
	var renewOwner, renewSession string
	var generation uint64
	var ttl time.Duration
	renew := &cobra.Command{Use: "renew ID", Args: cobra.ExactArgs(1), RunE: func(c *cobra.Command, a []string) error {
		if err := requireIterationTask(c, a[0]); err != nil {
			return err
		}
		if s.Coordination == nil {
			return missingCoordination()
		}
		r, err := s.Coordination.Renew(c.Context(), a[0], renewOwner, renewSession, generation, ttl)
		if err != nil {
			return err
		}
		return output.Write(out, jsonMode, r)
	}}
	renew.Flags().StringVar(&renewOwner, "owner", "", "lease owner")
	renew.Flags().StringVar(&renewSession, "credential", "", "lease credential")
	renew.Flags().Uint64Var(&generation, "fence", 0, "lease fencing token")
	renew.Flags().DurationVar(&ttl, "ttl", time.Minute, "lease duration")
	lease.AddCommand(renew)
	var claimOwner string
	var claimTTL time.Duration
	claim := &cobra.Command{Use: "claim ID", Args: cobra.ExactArgs(1), RunE: func(c *cobra.Command, a []string) error {
		if err := requireIterationTask(c, a[0]); err != nil {
			return core.NotApplied(err)
		}
		if s.Coordination == nil {
			return core.NotApplied(missingCoordination())
		}
		if err := s.EnsureTaskMutable(c.Context(), a[0]); err != nil {
			return core.NotApplied(err)
		}
		if status, ok := s.Tasks.(core.RequirementStatusProvider); ok {
			if _, err := status.CheckClaimRequirement(c.Context(), a[0]); err != nil {
				return core.NotApplied(err)
			}
		}
		var b [32]byte
		if _, err := rand.Read(b[:]); err != nil {
			return core.NotApplied(err)
		}
		secret := hex.EncodeToString(b[:])
		r, err := s.Coordination.Acquire(c.Context(), a[0], claimOwner, secret, claimTTL)
		if err != nil {
			if errors.Is(err, core.ErrLeaseConflict) {
				return core.NotApplied(err)
			}
			return err
		}
		if status, ok := s.Tasks.(core.RequirementStatusProvider); ok {
			if err := status.AfterClaimRequirement(c.Context(), a[0]); err != nil {
				writeErr := output.Write(out, jsonMode, map[string]any{"credential": secret, "fence": r.Generation, "expires_at": r.ExpiresAt})
				return errors.Join(fmt.Errorf("lease acquired but requirement status update failed; retain credential and reconcile: %w", err), writeErr)
			}
		}
		return core.NotApplied(output.Write(out, jsonMode, map[string]any{"credential": secret, "fence": r.Generation, "expires_at": r.ExpiresAt}))
	}}
	claim.Flags().StringVar(&claimOwner, "owner", "", "lease owner")
	claim.Flags().DurationVar(&claimTTL, "ttl", time.Minute, "lease duration")
	guardWrite(claim, false)
	lease.AddCommand(claim)
	var releaseOwner, releaseCredential string
	var releaseFence uint64
	release := &cobra.Command{Use: "release ID", Args: cobra.ExactArgs(1), RunE: func(c *cobra.Command, a []string) error {
		if err := requireIterationTask(c, a[0]); err != nil {
			return err
		}
		if s.Coordination == nil {
			return missingCoordination()
		}
		r, err := s.Coordination.Release(c.Context(), a[0], releaseOwner, releaseCredential, releaseFence)
		if err != nil {
			return err
		}
		return output.Write(out, jsonMode, r)
	}}
	release.Flags().StringVar(&releaseOwner, "owner", "", "lease owner")
	release.Flags().StringVar(&releaseCredential, "credential", "", "lease credential")
	release.Flags().Uint64Var(&releaseFence, "fence", 0, "fencing token")
	lease.AddCommand(release)
	var checked bool
	finish := &cobra.Command{Use: "finish-recovery ID", Args: cobra.ExactArgs(1), RunE: func(c *cobra.Command, a []string) error {
		if err := requireIterationTask(c, a[0]); err != nil {
			return err
		}
		if s.Coordination == nil {
			return missingCoordination()
		}
		if !checked {
			return fmt.Errorf("--confirm-reconciled is required after verifying all previous writes have ended and task state is reconciled")
		}
		r, err := s.Coordination.Get(c.Context(), a[0])
		if err != nil {
			return err
		}
		r, err = s.Coordination.CompleteRecovery(c.Context(), a[0], r.Revision)
		if err != nil {
			return err
		}
		return output.Write(out, jsonMode, r)
	}}
	finish.Flags().BoolVar(&checked, "confirm-reconciled", false, "confirm old writes have ended and task state is reconciled")
	lease.AddCommand(finish)

	applyCommandHelp(root)
	if e := root.Execute(); e != nil {
		fmt.Fprintln(errOut, "mpcm:", e)
		return 1
	}
	return 0
}
