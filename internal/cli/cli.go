// Package cli implements the mpcm command line.
package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/spf13/cobra"
	"io"
	"mpcm/internal/application"
	"mpcm/internal/domain"
	"mpcm/internal/output"
	"mpcm/internal/provider"
	"mpcm/internal/workspace"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const Version = "0.1.0-dev"

// Execute 使用进程标准输入执行命令，供 mpcm 入口调用。
func Execute(args []string, stdout, stderr io.Writer) int {
	return ExecuteWithInput(args, os.Stdin, stdout, stderr)
}

// ExecuteWithInput 支持在同一进程内复用命令，并显式注入标准输入。
type countingWriter struct {
	out   io.Writer
	bytes int64
}

func (w *countingWriter) Write(p []byte) (int, error) {
	n, err := w.out.Write(p)
	w.bytes += int64(n)
	return n, err
}
func ExecuteWithInput(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	counter := &countingWriter{out: stdout}
	stdout = counter
	var format, root, cursor string
	var limit int
	cmd := &cobra.Command{Use: "mpcm", Short: "Manage project context and tasks", SilenceErrors: true, SilenceUsage: true}
	cmd.SetIn(stdin)
	cmd.SetOut(stdout)
	cmd.SetErr(stderr)
	cmd.SetArgs(args)
	cmd.PersistentFlags().StringVar(&root, "root", "", "project workspace root")
	cmd.PersistentFlags().StringVar(&format, "format", "text", "output format: json or text")
	cmd.PersistentFlags().IntVar(&limit, "limit", 50, "maximum page size (1-200)")
	cmd.PersistentFlags().StringVar(&cursor, "cursor", "", "pagination cursor")
	cmd.PersistentPreRunE = func(c *cobra.Command, args []string) error {
		if format != "json" && format != "text" {
			return fmt.Errorf("invalid format: %s", format)
		}
		if limit < 1 || limit > 200 {
			return fmt.Errorf("limit must be between 1 and 200")
		}
		return nil
	}
	cmd.AddCommand(&cobra.Command{Use: "version", Short: "Print version", Args: cobra.NoArgs, RunE: func(c *cobra.Command, args []string) error {
		if format == "text" {
			_, err := fmt.Fprintln(stdout, Version)
			return err
		}
		return output.Write(stdout, output.Response{OK: true, Data: map[string]string{"version": Version}})
	}})
	write := func(data any) error {
		if format == "text" {
			return output.WriteText(stdout, data)
		}
		return output.Write(stdout, output.Response{OK: true, Data: data})
	}
	// 连接配置属于当前代码工作区，而不是共享状态 worktree。
	providerRoot := func() (string, error) {
		start := root
		if start == "" {
			var err error
			start, err = os.Getwd()
			if err != nil {
				return "", err
			}
		}
		start, err := filepath.Abs(start)
		if err != nil {
			return "", err
		}
		for {
			if _, err := os.Stat(filepath.Join(start, ".mpcm-local", "provider")); err == nil {
				return start, nil
			}
			if _, err := os.Stat(filepath.Join(start, ".mpcm-provider.yaml")); err == nil {
				return start, nil
			} else if !os.IsNotExist(err) {
				return "", err
			}
			if _, err := os.Stat(filepath.Join(start, ".git")); err == nil {
				return start, nil
			}
			if _, err := os.Stat(filepath.Join(start, ".project", "project.yaml")); err == nil {
				return start, nil
			}
			if root != "" {
				return start, nil
			}
			parent := filepath.Dir(start)
			if parent == start {
				return start, nil
			}
			start = parent
		}
	}
	defaultLocalIteration := func() (string, error) {
		dir, err := providerRoot()
		if err != nil {
			return "", err
		}
		if _, err = os.Lstat(filepath.Join(dir, ".mpcm-local", "current-iteration.json")); os.IsNotExist(err) {
			return "", nil
		} else if err != nil {
			return "", err
		}
		service, err := provider.Open(dir)
		if err != nil {
			return "", err
		}
		selected, err := service.CurrentIteration(context.Background())
		if err != nil {
			return "", err
		}
		return selected.ID, nil
	}

	providerCmd := &cobra.Command{Use: "provider", Short: "Inspect the configured provider"}
	providerCmd.AddCommand(&cobra.Command{Use: "show", Args: cobra.NoArgs, RunE: func(c *cobra.Command, args []string) error {
		dir, err := providerRoot()
		if err != nil {
			return err
		}
		name, err := provider.Selected(dir)
		if err != nil {
			return err
		}
		return write(map[string]string{"provider": name})
	}})
	providerCmd.AddCommand(&cobra.Command{Use: "iterations [QUERY]", Short: "Search iterations", Args: cobra.MaximumNArgs(1), RunE: func(c *cobra.Command, args []string) error {
		dir, err := providerRoot()
		if err != nil {
			return err
		}
		service, err := provider.Open(dir)
		if err != nil {
			return err
		}
		page, err := service.ListIterations(c.Context())
		if err != nil {
			return err
		}
		if len(args) > 0 {
			filtered := make([]provider.Iteration, 0, len(page.Items))
			for _, item := range page.Items {
				if strings.Contains(strings.ToLower(item.Name), strings.ToLower(args[0])) {
					filtered = append(filtered, item)
				}
			}
			page.Items = filtered
		}
		return write(page)
	}})
	providerCmd.AddCommand(&cobra.Command{Use: "iteration-tasks ID", Short: "List iteration tasks", Args: cobra.ExactArgs(1), RunE: func(c *cobra.Command, args []string) error {
		dir, err := providerRoot()
		if err != nil {
			return err
		}
		service, err := provider.Open(dir)
		if err != nil {
			return err
		}
		page, err := service.ListTasks(c.Context(), args[0], "", limit, cursor)
		if err != nil {
			return err
		}
		return write(page)
	}})

	cmd.AddCommand(providerCmd)
	connectCmd := &cobra.Command{Use: "connect PROVIDER", Short: "Connect and select a provider", Args: cobra.ExactArgs(1), RunE: func(c *cobra.Command, args []string) error {
		dir, err := providerRoot()
		if err != nil {
			return err
		}
		if err := provider.Connect(c.Context(), dir, args[0], c.InOrStdin(), c.ErrOrStderr(), isTerminal(c.InOrStdin())); err != nil {
			return err
		}
		return write(map[string]string{"provider": args[0]})
	}}
	cmd.AddCommand(connectCmd)
	preRun := cmd.PersistentPreRunE
	cmd.PersistentPreRunE = func(c *cobra.Command, args []string) error {
		if err := preRun(c, args); err != nil {
			return err
		}
		if c.Parent() == providerCmd || c == providerCmd || c == connectCmd || c.Name() == "version" || c.Name() == "help" || c.Name() == "completion" {
			return nil
		}
		dir, err := providerRoot()
		if err != nil {
			return err
		}
		if err = provider.CheckCommand(dir, c.CommandPath()); err != nil {
			return err
		}
		return nil
	}
	sharedCmd := &cobra.Command{Use: "state", Short: "Manage shared project state"}
	sharedCmd.AddCommand(&cobra.Command{Use: "migrate", Short: "Copy local project data into shared state", Args: cobra.NoArgs, RunE: func(c *cobra.Command, args []string) error {
		source := root
		if source == "" {
			var err error
			source, err = os.Getwd()
			if err != nil {
				return err
			}
		}
		original := source
		source, err := workspace.Discover(source, source)
		if err != nil {
			return err
		}
		if shared, e := workspace.SharedRoot(original); e == nil && source == shared {
			source = filepath.Dir(shared)
		}
		target, err := application.MigrateShared(context.Background(), source)
		if err != nil {
			return err
		}
		return write(map[string]string{"path": target, "backup": source, "branch": "mpcm/state"})
	}})
	sharedCmd.AddCommand(&cobra.Command{Use: "attach", Short: "Attach to existing remote state branch", Args: cobra.NoArgs, RunE: func(c *cobra.Command, args []string) error {
		source := root
		if source == "" {
			var err error
			source, err = os.Getwd()
			if err != nil {
				return err
			}
		}
		target, err := application.AttachShared(context.Background(), source)
		if err != nil {
			return err
		}
		return write(map[string]string{"path": target, "branch": "mpcm/state"})
	}})
	cmd.AddCommand(sharedCmd)
	var syncCheck, syncNoInteractive bool
	syncCmd := &cobra.Command{Use: "sync", Short: "Commit and synchronize shared project state", Args: cobra.NoArgs, RunE: func(c *cobra.Command, args []string) error {
		cwd, err := os.Getwd()
		if err != nil {
			return err
		}
		dir, err := workspace.Discover(root, cwd)
		if err != nil {
			searchFrom := cwd
			if root != "" {
				searchFrom = root
			}
			if errors.Is(err, os.ErrNotExist) {
				if _, e := workspace.SharedRoot(searchFrom); e == nil {
					return fmt.Errorf("shared state is not configured; run 'mpcm state attach' to connect to origin/mpcm/state, or initialize a project first")
				}
			}
			return err
		}
		sharedFrom := cwd
		if root != "" {
			sharedFrom = root
		}
		shared, err := workspace.SharedRoot(sharedFrom)
		if err != nil {
			return err
		}
		if dir != shared {
			return fmt.Errorf("shared state is not configured; run mpcm state migrate first")
		}
		opts := application.SyncOptions{Interactive: !syncNoInteractive && isTerminal(stdin), Stdin: stdin, Stderr: stderr}
		if syncCheck {
			result, err := application.CheckShared(c.Context(), dir, opts)
			if err != nil {
				return err
			}
			return write(result)
		}
		rev, err := application.SyncSharedWithOptions(c.Context(), dir, opts)
		if err != nil {
			return err
		}
		return write(map[string]string{"revision": rev})
	}}
	syncCmd.Flags().BoolVar(&syncCheck, "check", false, "check remote access without writing")
	syncCmd.Flags().BoolVar(&syncNoInteractive, "no-interactive", false, "disable authentication prompts")
	cmd.AddCommand(syncCmd)
	defer func() {
		selected, _, err := cmd.Find(args)
		if err != nil || selected == nil || selected == cmd || selected.Name() == "stats" || selected.Name() == "help" || selected.Name() == "completion" || counter.bytes == 0 {
			return
		}
		cwd, e := os.Getwd()
		if e != nil {
			return
		}
		dir, e := workspace.Discover(root, cwd)
		if e != nil {
			return
		}
		_ = application.RecordOutput(context.Background(), dir, selected.CommandPath(), counter.bytes)
	}()
	var file string
	initCmd := &cobra.Command{Use: "init", Short: "Initialize a project", Args: cobra.NoArgs, RunE: func(c *cobra.Command, args []string) error {
		var r io.Reader
		if file == "-" {
			r = c.InOrStdin()
		} else {
			f, err := os.Open(file)
			if err != nil {
				return err
			}
			defer f.Close()
			r = f
		}
		b, err := io.ReadAll(io.LimitReader(r, domain.MaxInputBytes+1))
		if err != nil {
			return err
		}
		target := root
		if target == "" {
			target, err = os.Getwd()
			if err != nil {
				return err
			}
		}
		dir, err := providerRoot()
		if err != nil {
			return err
		}
		service, err := provider.Open(dir)
		if err != nil {
			return err
		}
		result, err := service.Initialize(c.Context(), target, b)
		if err != nil {
			return err
		}
		return write(result)
	}}
	initCmd.Flags().StringVar(&file, "file", "", "project YAML file, or - for stdin")
	_ = initCmd.MarkFlagRequired("file")
	cmd.AddCommand(initCmd)

	project := &cobra.Command{Use: "project", Short: "Inspect project definition"}
	project.AddCommand(&cobra.Command{Use: "info", Args: cobra.NoArgs, RunE: func(c *cobra.Command, args []string) error {
		dir, err := providerRoot()
		if err != nil {
			return err
		}
		service, err := provider.Open(dir)
		if err != nil {
			return err
		}
		value, err := service.ProjectInfo(c.Context())
		if err != nil {
			return err
		}
		return write(value)
	}})
	var updateFile, expectedHash string
	update := &cobra.Command{Use: "update", Args: cobra.NoArgs, RunE: func(c *cobra.Command, args []string) error {
		var reader io.Reader
		if updateFile == "-" {
			reader = c.InOrStdin()
		} else {
			f, err := os.Open(updateFile)
			if err != nil {
				return err
			}
			defer f.Close()
			reader = f
		}
		data, err := io.ReadAll(io.LimitReader(reader, domain.MaxInputBytes+1))
		if err != nil {
			return err
		}
		dir, err := providerRoot()
		if err != nil {
			return err
		}
		service, err := provider.Open(dir)
		if err != nil {
			return err
		}
		result, err := service.UpdateProject(c.Context(), data, expectedHash)
		if err != nil {
			return err
		}
		return write(result)
	}}
	update.Flags().StringVar(&updateFile, "file", "", "project YAML file")
	update.Flags().StringVar(&expectedHash, "expected-hash", "", "current project hash")
	_ = update.MarkFlagRequired("file")
	_ = update.MarkFlagRequired("expected-hash")
	project.AddCommand(update)
	cmd.AddCommand(project)
	module := &cobra.Command{Use: "iteration", Short: "Manage iterations"}
	module.AddCommand(&cobra.Command{Use: "list", Args: cobra.NoArgs, RunE: func(c *cobra.Command, args []string) error {
		dir, err := providerRoot()
		if err != nil {
			return err
		}
		service, err := provider.Open(dir)
		if err != nil {
			return err
		}
		page, err := service.ListIterations(c.Context())
		if err != nil {
			return err
		}
		return write(page)
	}})
	module.AddCommand(&cobra.Command{Use: "current", Short: "Show the current iteration", Args: cobra.NoArgs, RunE: func(c *cobra.Command, args []string) error {
		dir, err := providerRoot()
		if err != nil {
			return err
		}
		service, err := provider.Open(dir)
		if err != nil {
			return err
		}
		value, err := service.CurrentIteration(c.Context())
		if err != nil {
			return err
		}
		return write(value)
	}})
	module.AddCommand(&cobra.Command{Use: "use ID", Short: "Select the current iteration", Args: cobra.ExactArgs(1), RunE: func(c *cobra.Command, args []string) error {
		dir, err := providerRoot()
		if err != nil {
			return err
		}
		service, err := provider.Open(dir)
		if err != nil {
			return err
		}
		value, err := service.UseIteration(c.Context(), args[0])
		if err != nil {
			return err
		}
		return write(value)
	}})
	var designFile, tasksFile string
	importCmd := &cobra.Command{Use: "import ITERATION", Args: cobra.ExactArgs(1), RunE: func(c *cobra.Command, args []string) error {
		if designFile == "-" && tasksFile == "-" {
			return fmt.Errorf("only one input may use stdin")
		}
		read := func(path string) ([]byte, error) {
			var r io.Reader
			if path == "-" {
				r = c.InOrStdin()
			} else {
				f, err := os.Open(path)
				if err != nil {
					return nil, err
				}
				defer f.Close()
				r = f
			}
			return io.ReadAll(io.LimitReader(r, domain.MaxInputBytes+1))
		}
		design, err := read(designFile)
		if err != nil {
			return err
		}
		tasks, err := read(tasksFile)
		if err != nil {
			return err
		}
		dir, err := providerRoot()
		if err != nil {
			return err
		}
		service, err := provider.Open(dir)
		if err != nil {
			return err
		}
		value, err := service.ImportIteration(c.Context(), args[0], design, tasks)
		if err != nil {
			return err
		}
		return write(value)
	}}
	importCmd.Flags().StringVar(&designFile, "design", "", "design markdown")
	importCmd.Flags().StringVar(&tasksFile, "tasks", "", "task YAML")
	_ = importCmd.MarkFlagRequired("design")
	_ = importCmd.MarkFlagRequired("tasks")
	module.AddCommand(importCmd)
	var section string
	var sections, full bool
	designCmd := &cobra.Command{Use: "design ITERATION", Args: cobra.ExactArgs(1), RunE: func(c *cobra.Command, args []string) error {
		dir, err := providerRoot()
		if err != nil {
			return err
		}
		service, err := provider.Open(dir)
		if err != nil {
			return err
		}
		result, err := service.ReadDesign(c.Context(), args[0], section, sections, full)
		if err != nil {
			return err
		}
		return write(result)
	}}
	designCmd.Flags().StringVar(&section, "section", "", "section ID")
	designCmd.Flags().BoolVar(&sections, "sections", false, "list sections")
	designCmd.Flags().BoolVar(&full, "full", false, "read complete design")
	module.AddCommand(designCmd)
	module.AddCommand(&cobra.Command{Use: "hashes ITERATION", Short: "Show current design and task definition hashes", Args: cobra.ExactArgs(1), RunE: func(c *cobra.Command, args []string) error {
		dir, err := providerRoot()
		if err != nil {
			return err
		}
		service, err := provider.Open(dir)
		if err != nil {
			return err
		}
		result, err := service.Hashes(c.Context(), args[0])
		if err != nil {
			return err
		}
		return write(result)
	}})

	var replaceDesign, replaceTasks, designHash, tasksHash string
	replaceCmd := &cobra.Command{Use: "replace-design ITERATION", Short: "Replace an iteration design and task references", Args: cobra.ExactArgs(1), RunE: func(c *cobra.Command, args []string) error {
		if replaceDesign == "-" && replaceTasks == "-" {
			return fmt.Errorf("only one input may use stdin")
		}
		read := func(path string) ([]byte, error) {
			var r io.Reader
			if path == "-" {
				r = c.InOrStdin()
			} else {
				f, err := os.Open(path)
				if err != nil {
					return nil, err
				}
				defer f.Close()
				r = f
			}
			return io.ReadAll(io.LimitReader(r, domain.MaxInputBytes+1))
		}
		design, err := read(replaceDesign)
		if err != nil {
			return err
		}
		tasks, err := read(replaceTasks)
		if err != nil {
			return err
		}
		dir, err := providerRoot()
		if err != nil {
			return err
		}
		service, err := provider.Open(dir)
		if err != nil {
			return err
		}
		if err = service.ReplaceDesign(c.Context(), args[0], provider.PlanOptions{Design: design, Tasks: tasks, ExpectedDesignHash: designHash, ExpectedTasksHash: tasksHash}); err != nil {
			return err
		}
		return write(map[string]string{"iteration": args[0]})
	}}
	replaceCmd.Flags().StringVar(&replaceDesign, "design", "", "new design")
	replaceCmd.Flags().StringVar(&replaceTasks, "tasks", "", "new task definitions")
	replaceCmd.Flags().StringVar(&designHash, "expected-design-hash", "", "current design hash")
	replaceCmd.Flags().StringVar(&tasksHash, "expected-tasks-hash", "", "current tasks hash")
	for _, f := range []string{"design", "tasks", "expected-design-hash", "expected-tasks-hash"} {
		_ = replaceCmd.MarkFlagRequired(f)
	}
	module.AddCommand(replaceCmd)
	var planDesign, planTasks, planDesignHash, planTasksHash string
	plan := &cobra.Command{Use: "apply-plan ITERATION", Short: "Apply an agent-generated design and task plan", Args: cobra.ExactArgs(1), RunE: func(c *cobra.Command, args []string) error {
		design, err := os.ReadFile(planDesign)
		if err != nil {
			return err
		}
		tasks, err := os.ReadFile(planTasks)
		if err != nil {
			return err
		}
		dir, err := providerRoot()
		if err != nil {
			return err
		}
		service, err := provider.Open(dir)
		if err != nil {
			return err
		}
		if err = service.ApplyPlan(c.Context(), args[0], provider.PlanOptions{Design: design, Tasks: tasks, ExpectedDesignHash: planDesignHash, ExpectedTasksHash: planTasksHash}); err != nil {
			return err
		}
		return write(map[string]string{"iteration": args[0]})
	}}
	plan.Flags().StringVar(&planDesign, "design", "", "design Markdown file")
	plan.Flags().StringVar(&planTasks, "tasks", "", "complete task YAML file")
	plan.Flags().StringVar(&planDesignHash, "expected-design-hash", "", "current design hash")
	plan.Flags().StringVar(&planTasksHash, "expected-tasks-hash", "", "current task definitions hash")
	for _, f := range []string{"design", "tasks", "expected-design-hash", "expected-tasks-hash"} {
		_ = plan.MarkFlagRequired(f)
	}
	module.AddCommand(plan)
	var iterationName, iterationStart, iterationEnd string
	createIteration := &cobra.Command{Use: "create [ID]", Short: "Create an iteration", Args: cobra.MaximumNArgs(1), RunE: func(c *cobra.Command, args []string) error {
		dir, err := providerRoot()
		if err != nil {
			return err
		}
		service, err := provider.Open(dir)
		if err != nil {
			return err
		}
		id := ""
		if len(args) != 0 {
			id = args[0]
		}
		created, err := service.CreateIteration(c.Context(), provider.CreateIterationOptions{ID: id, Name: iterationName, Start: iterationStart, End: iterationEnd})
		if err != nil {
			return err
		}
		return write(created)
	}}
	createIteration.Flags().StringVar(&iterationName, "name", "", "iteration name")
	createIteration.Flags().StringVar(&iterationStart, "start", "", "start date (YYYY-MM-DD)")
	createIteration.Flags().StringVar(&iterationEnd, "end", "", "end date (YYYY-MM-DD)")
	_ = createIteration.MarkFlagRequired("name")
	module.AddCommand(createIteration)
	module.AddCommand(&cobra.Command{Use: "bind ITERATION LINKED-ID", Short: "Bind an iteration to a linked iteration", Args: cobra.ExactArgs(2), RunE: func(c *cobra.Command, args []string) error {
		dir, err := providerRoot()
		if err != nil {
			return err
		}
		service, err := provider.Open(dir)
		if err != nil {
			return err
		}
		value, err := service.BindIteration(c.Context(), args[0], args[1])
		if err != nil {
			return err
		}
		return write(value)
	}})
	module.AddCommand(&cobra.Command{Use: "sync ITERATION", Short: "Synchronize iteration tasks", Args: cobra.ExactArgs(1), RunE: func(c *cobra.Command, args []string) error {
		dir, err := providerRoot()
		if err != nil {
			return err
		}
		service, err := provider.Open(dir)
		if err != nil {
			return err
		}
		result, err := service.SyncIteration(c.Context(), args[0])
		if err != nil {
			return err
		}
		return write(result)
	}})
	cmd.AddCommand(module)
	workspaceRoot := func() (string, error) {
		cwd, err := os.Getwd()
		if err != nil {
			return "", err
		}
		return workspace.Discover(root, cwd)
	}
	userCmd := &cobra.Command{Use: "user", Short: "Manage the local current user"}
	userCmd.AddCommand(&cobra.Command{Use: "set ID", Short: "Set the current user ID", Args: cobra.MinimumNArgs(1), RunE: func(c *cobra.Command, args []string) error {
		dir, err := workspaceRoot()
		if err != nil {
			return err
		}
		id := strings.Join(args, " ")
		if err = application.SetCurrentUser(context.Background(), dir, id); err != nil {
			return err
		}
		return write(application.CurrentUser{ID: id})
	}})
	userCmd.AddCommand(&cobra.Command{Use: "show", Short: "Show the current user ID", Args: cobra.NoArgs, RunE: func(c *cobra.Command, args []string) error {
		dir, err := workspaceRoot()
		if err != nil {
			return err
		}
		user, err := application.GetCurrentUser(context.Background(), dir)
		if err != nil {
			return err
		}
		return write(user)
	}})
	cmd.AddCommand(userCmd)
	var taskModule, taskStatus string
	task := &cobra.Command{Use: "task", Short: "Inspect project tasks"}
	list := &cobra.Command{Use: "list", Args: cobra.NoArgs, RunE: func(c *cobra.Command, args []string) error {
		dir, err := providerRoot()
		if err != nil {
			return err
		}
		service, err := provider.Open(dir)
		if err != nil {
			return err
		}
		page, err := service.ListTasks(c.Context(), taskModule, taskStatus, limit, cursor)
		if err != nil {
			return err
		}
		return write(page)
	}}
	list.Flags().StringVar(&taskModule, "module", "", "module ID (legacy)")
	_ = list.Flags().MarkHidden("module")
	list.Flags().StringVar(&taskModule, "iteration", "", "iteration ID")
	list.Flags().StringVar(&taskStatus, "status", "", "task status")
	task.AddCommand(list)

	task.AddCommand(&cobra.Command{Use: "dependencies ID", Short: "Read task dependencies", Args: cobra.ExactArgs(1), RunE: func(c *cobra.Command, args []string) error {
		dir, err := providerRoot()
		if err != nil {
			return err
		}
		service, err := provider.Open(dir)
		if err != nil {
			return err
		}
		value, err := service.Dependencies(c.Context(), args[0])
		if err != nil {
			return err
		}
		return write(value)
	}})
	var dependencyID string
	dependencyAdd := &cobra.Command{Use: "dependency-add ID", Short: "Add a prerequisite", Args: cobra.ExactArgs(1), RunE: func(c *cobra.Command, args []string) error {
		dir, err := providerRoot()
		if err != nil {
			return err
		}
		service, err := provider.Open(dir)
		if err != nil {
			return err
		}
		value, err := service.AddDependency(c.Context(), args[0], dependencyID)
		if err != nil {
			return err
		}
		return write(value)
	}}
	dependencyAdd.Flags().StringVar(&dependencyID, "depends-on", "", "prerequisite task ID")
	_ = dependencyAdd.MarkFlagRequired("depends-on")
	task.AddCommand(dependencyAdd)

	var createTitle, createDescription, createParent, createIterationID string
	createTask := &cobra.Command{Use: "create", Short: "Create a task", Args: cobra.NoArgs, RunE: func(c *cobra.Command, args []string) error {
		dir, err := providerRoot()
		if err != nil {
			return err
		}
		service, err := provider.Open(dir)
		if err != nil {
			return err
		}
		created, err := service.CreateTask(c.Context(), provider.CreateTaskOptions{Iteration: createIterationID, Title: createTitle, Description: createDescription, ParentID: createParent})
		if err != nil {
			return err
		}
		return write(created)
	}}
	createTask.Flags().StringVar(&createIterationID, "iteration", "", "iteration ID")
	createTask.Flags().StringVar(&createTitle, "title", "", "task title")
	createTask.Flags().StringVar(&createDescription, "description", "", "task description")
	createTask.Flags().StringVar(&createParent, "parent", "", "parent task ID")
	_ = createTask.MarkFlagRequired("title")
	task.AddCommand(createTask)
	var batchPlanFile, batchReceipt, batchIteration string
	createBatch := &cobra.Command{Use: "create-batch", Short: "Create tasks from a plan", Args: cobra.NoArgs, RunE: func(c *cobra.Command, args []string) error {
		dir, err := providerRoot()
		if err != nil {
			return err
		}
		service, err := provider.Open(dir)
		if err != nil {
			return err
		}
		f, err := os.Open(batchPlanFile)
		if err != nil {
			return err
		}
		defer f.Close()
		data, err := io.ReadAll(io.LimitReader(f, domain.MaxInputBytes+1))
		if err != nil {
			return err
		}
		if len(data) > domain.MaxInputBytes {
			return fmt.Errorf("task plan too large")
		}
		result, err := service.CreateBatch(c.Context(), provider.BatchCreateOptions{Iteration: batchIteration, Plan: data, Receipt: batchReceipt})
		if err != nil {
			return fmt.Errorf("%w (receipt: %s)", err, batchReceipt)
		}
		return write(result)
	}}
	createBatch.Flags().StringVar(&batchPlanFile, "file", "", "task plan YAML file")
	createBatch.Flags().StringVar(&batchIteration, "iteration", "", "iteration ID")
	createBatch.Flags().StringVar(&batchReceipt, "receipt", "", "persistent creation receipt path")
	for _, flag := range []string{"file", "receipt"} {
		_ = createBatch.MarkFlagRequired(flag)
	}
	task.AddCommand(createBatch)

	task.AddCommand(&cobra.Command{Use: "get ID", Args: cobra.ExactArgs(1), RunE: func(c *cobra.Command, args []string) error {
		dir, err := providerRoot()
		if err != nil {
			return err
		}
		service, err := provider.Open(dir)
		if err != nil {
			return err
		}
		item, err := service.GetTask(c.Context(), args[0])
		if err != nil {
			return err
		}
		return write(item)
	}})
	task.AddCommand(&cobra.Command{Use: "workflows ID", Short: "List available task statuses", Args: cobra.ExactArgs(1), RunE: func(c *cobra.Command, args []string) error {
		dir, err := providerRoot()
		if err != nil {
			return err
		}
		service, err := provider.Open(dir)
		if err != nil {
			return err
		}
		result, err := service.Transitions(c.Context(), args[0])
		if err != nil {
			return err
		}
		return write(result)
	}})
	var refsFile string
	refsSet := &cobra.Command{Use: "refs-set ID", Short: "Update task design references", Args: cobra.ExactArgs(1), RunE: func(c *cobra.Command, args []string) error {
		dir, err := providerRoot()
		if err != nil {
			return err
		}
		service, err := provider.Open(dir)
		if err != nil {
			return err
		}
		var r io.Reader
		if refsFile == "-" {
			r = c.InOrStdin()
		} else {
			f, e := os.Open(refsFile)
			if e != nil {
				return e
			}
			defer f.Close()
			r = f
		}
		data, err := io.ReadAll(io.LimitReader(r, domain.MaxInputBytes+1))
		if err != nil {
			return err
		}
		if len(data) > domain.MaxInputBytes {
			return fmt.Errorf("reference file too large")
		}
		var refs []domain.DesignRef
		if err = json.Unmarshal(data, &refs); err != nil || refs == nil {
			return fmt.Errorf("reference file must be a JSON array")
		}
		result, err := service.SetReferences(c.Context(), []provider.ReferenceUpdate{{ID: args[0], Refs: refs}})
		if err != nil {
			return err
		}
		return write(result)
	}}
	refsSet.Flags().StringVar(&refsFile, "file", "", "JSON design references file or -")
	_ = refsSet.MarkFlagRequired("file")
	task.AddCommand(refsSet)
	var batchRefsFile string
	refsBatch := &cobra.Command{Use: "refs-batch", Short: "Update task design references", Args: cobra.NoArgs, RunE: func(c *cobra.Command, args []string) error {
		dir, err := providerRoot()
		if err != nil {
			return err
		}
		service, err := provider.Open(dir)
		if err != nil {
			return err
		}
		f, err := os.Open(batchRefsFile)
		if err != nil {
			return err
		}
		defer f.Close()
		data, err := io.ReadAll(io.LimitReader(f, domain.MaxInputBytes+1))
		if err != nil {
			return err
		}
		if len(data) > domain.MaxInputBytes {
			return fmt.Errorf("reference file too large")
		}
		var updates []provider.ReferenceUpdate
		if err = json.Unmarshal(data, &updates); err != nil {
			return err
		}
		result, err := service.SetReferences(c.Context(), updates)
		if err != nil {
			return err
		}
		return write(result)
	}}
	refsBatch.Flags().StringVar(&batchRefsFile, "file", "", "JSON reference update array")
	_ = refsBatch.MarkFlagRequired("file")
	task.AddCommand(refsBatch)
	var nextModule string
	next := &cobra.Command{Use: "next", Args: cobra.NoArgs, RunE: func(c *cobra.Command, args []string) error {
		dir, err := providerRoot()
		if err != nil {
			return err
		}
		service, err := provider.Open(dir)
		if err != nil {
			return err
		}
		nextLimit := limit
		if !c.Flags().Changed("limit") && !c.InheritedFlags().Changed("limit") {
			nextLimit = 1
		}
		items, err := service.Next(c.Context(), nextModule, nextLimit)
		if err != nil {
			return err
		}
		return write(items)
	}}
	next.Flags().StringVar(&nextModule, "module", "", "module ID (legacy)")
	_ = next.Flags().MarkHidden("module")
	next.Flags().StringVar(&nextModule, "iteration", "", "iteration ID")
	task.AddCommand(next)
	var actor, reason, session string
	var forceClaim bool
	var lease time.Duration
	var expectedVersion int
	var transitionStatus, transitionActor, transitionSession, transitionReason string
	var transitionVersion int
	transition := &cobra.Command{Use: "transition ID", Short: "Transition task status", Args: cobra.ExactArgs(1), RunE: func(c *cobra.Command, args []string) error {
		dir, err := providerRoot()
		if err != nil {
			return err
		}
		service, err := provider.Open(dir)
		if err != nil {
			return err
		}
		result, err := service.Transition(c.Context(), args[0], provider.TransitionOptions{Status: transitionStatus, Actor: transitionActor, SessionID: transitionSession, Version: transitionVersion, Reason: transitionReason})
		if err != nil {
			return err
		}
		return write(result)
	}}
	transition.Flags().StringVar(&transitionStatus, "status", "", "target status")
	transition.Flags().StringVar(&transitionActor, "actor", "", "actor ID")
	transition.Flags().StringVar(&transitionSession, "session", "", "session ID")
	transition.Flags().StringVar(&transitionReason, "reason", "", "transition reason")
	transition.Flags().IntVar(&transitionVersion, "expected-version", 0, "current version")
	_ = transition.MarkFlagRequired("status")
	task.AddCommand(transition)

	claim := &cobra.Command{Use: "claim ID", Args: cobra.ExactArgs(1), RunE: func(c *cobra.Command, args []string) error {
		dir, err := providerRoot()
		if err != nil {
			return err
		}
		service, err := provider.Open(dir)
		if err != nil {
			return err
		}
		change, err := service.Claim(c.Context(), args[0], provider.ClaimOptions{Actor: actor, Duration: lease, Force: forceClaim, LeaseSpecified: c.Flags().Changed("lease")})
		if err != nil {
			return err
		}
		return write(change)
	}}
	claim.Flags().StringVar(&actor, "actor", "", "actor ID")
	claim.Flags().DurationVar(&lease, "lease", 30*time.Minute, "lease duration")
	claim.Flags().BoolVar(&forceClaim, "force", false, "force claim an in-progress task")
	task.AddCommand(claim)
	var assignee string
	assign := &cobra.Command{Use: "assign ID", Short: "Set or clear the assignee", Args: cobra.ExactArgs(1), RunE: func(c *cobra.Command, args []string) error {
		dir, err := providerRoot()
		if err != nil {
			return err
		}
		service, err := provider.Open(dir)
		if err != nil {
			return err
		}
		value, err := service.Assign(c.Context(), args[0], assignee)
		if err != nil {
			return err
		}
		return write(value)
	}}
	assign.Flags().StringVar(&assignee, "user", "", "user ID (empty clears the assignee)")
	_ = assign.MarkFlagRequired("user")
	task.AddCommand(assign)
	renew := &cobra.Command{Use: "renew ID", Args: cobra.ExactArgs(1), RunE: func(c *cobra.Command, args []string) error {
		dir, err := providerRoot()
		if err != nil {
			return err
		}
		service, err := provider.Open(dir)
		if err != nil {
			return err
		}
		change, err := service.Renew(c.Context(), args[0], provider.RenewOptions{Actor: actor, SessionID: session, Version: expectedVersion, Duration: lease})
		if err != nil {
			return err
		}
		return write(change)
	}}
	renew.Flags().StringVar(&actor, "actor", "", "actor ID")
	renew.Flags().StringVar(&session, "session", "", "session ID returned by claim")
	renew.Flags().DurationVar(&lease, "lease", 30*time.Minute, "lease duration")
	renew.Flags().IntVar(&expectedVersion, "expected-version", 0, "current version")
	_ = renew.MarkFlagRequired("actor")
	_ = renew.MarkFlagRequired("session")
	_ = renew.MarkFlagRequired("expected-version")
	task.AddCommand(renew)
	recoverCmd := &cobra.Command{Use: "recover ID", Args: cobra.ExactArgs(1), RunE: func(c *cobra.Command, args []string) error {
		dir, err := providerRoot()
		if err != nil {
			return err
		}
		service, err := provider.Open(dir)
		if err != nil {
			return err
		}
		value, err := service.Recover(c.Context(), args[0], actor, reason)
		if err != nil {
			return err
		}
		return write(value)
	}}
	recoverCmd.Flags().StringVar(&actor, "actor", "", "actor ID")
	recoverCmd.Flags().StringVar(&reason, "reason", "", "recovery reason")
	_ = recoverCmd.MarkFlagRequired("actor")
	_ = recoverCmd.MarkFlagRequired("reason")
	task.AddCommand(recoverCmd)
	var updateStatus, updateActor, updateReason, updateSession, evidenceFile string
	var updateVersion int
	taskUpdate := &cobra.Command{Use: "update ID", Args: cobra.ExactArgs(1), RunE: func(c *cobra.Command, args []string) error {
		dir, err := providerRoot()
		if err != nil {
			return err
		}
		service, err := provider.Open(dir)
		if err != nil {
			return err
		}
		var evidence []byte
		if evidenceFile != "" {
			var r io.Reader
			if evidenceFile == "-" {
				r = c.InOrStdin()
			} else {
				f, e := os.Open(evidenceFile)
				if e != nil {
					return e
				}
				defer f.Close()
				r = f
			}
			evidence, err = io.ReadAll(io.LimitReader(r, domain.MaxInputBytes+1))
			if err != nil {
				return err
			}
		}
		change, err := service.Transition(c.Context(), args[0], provider.TransitionOptions{Status: updateStatus, Actor: updateActor, Version: updateVersion, SessionID: updateSession, Reason: updateReason, Evidence: evidence})
		if err != nil {
			return err
		}
		return write(change)
	}}
	taskUpdate.Flags().StringVar(&updateStatus, "status", "", "new status")
	taskUpdate.Flags().StringVar(&updateActor, "actor", "", "actor ID")
	taskUpdate.Flags().StringVar(&updateSession, "session", "", "session ID returned by claim")
	taskUpdate.Flags().StringVar(&updateReason, "reason", "", "transition reason")
	taskUpdate.Flags().StringVar(&evidenceFile, "evidence-file", "", "evidence YAML")
	taskUpdate.Flags().IntVar(&updateVersion, "expected-version", 0, "current version")
	_ = taskUpdate.MarkFlagRequired("status")
	task.AddCommand(taskUpdate)
	var maxTokens int
	var manifestFile string
	var reuseKnown bool
	contextCmd := &cobra.Command{Use: "context ID", Args: cobra.ExactArgs(1), RunE: func(c *cobra.Command, args []string) error {
		if (manifestFile != "") != reuseKnown {
			return fmt.Errorf("--known-manifest and --reuse-known must be provided together")
		}
		var known map[string]string
		if manifestFile != "" {
			f, err := os.Open(manifestFile)
			if err != nil {
				return err
			}
			defer f.Close()
			known, err = application.ReadManifest(f)
			if err != nil {
				return err
			}
		}
		dir, err := providerRoot()
		if err != nil {
			return err
		}
		service, err := provider.Open(dir)
		if err != nil {
			return err
		}
		data, err := service.Context(c.Context(), args[0], provider.ContextOptions{MaxTokens: maxTokens, Known: known, ReuseKnown: reuseKnown})
		if err != nil {
			return err
		}
		return write(data)
	}}
	contextCmd.Flags().IntVar(&maxTokens, "max-tokens", 6000, "UTF-8 byte proxy budget")
	contextCmd.Flags().StringVar(&manifestFile, "known-manifest", "", "JSON section hash manifest")
	contextCmd.Flags().BoolVar(&reuseKnown, "reuse-known", false, "confirm known sections remain in the current context")
	task.AddCommand(contextCmd)
	var bulkModule, bulkPath string
	bulk := &cobra.Command{Use: "bulk-update", Args: cobra.NoArgs, RunE: func(c *cobra.Command, args []string) error {
		if bulkModule == "" {
			var err error
			bulkModule, err = defaultLocalIteration()
			if err != nil {
				return err
			}
			if bulkModule == "" {
				return fmt.Errorf("iteration is required")
			}
		}
		var r io.Reader
		if bulkPath == "-" {
			r = c.InOrStdin()
		} else {
			f, err := os.Open(bulkPath)
			if err != nil {
				return err
			}
			defer f.Close()
			r = f
		}
		updates, err := readBulk(r, bulkModule)
		if err != nil {
			return err
		}
		dir, err := providerRoot()
		if err != nil {
			return err
		}
		service, err := provider.Open(dir)
		if err != nil {
			return err
		}
		value, err := service.BulkUpdate(c.Context(), updates)
		if err != nil {
			return err
		}
		return write(value)
	}}
	bulk.Flags().StringVar(&bulkModule, "module", "", "legacy iteration ID")
	_ = bulk.Flags().MarkHidden("module")
	bulk.Flags().StringVar(&bulkModule, "iteration", "", "iteration ID")
	bulk.Flags().StringVar(&bulkPath, "file", "", "updates YAML")
	_ = bulk.MarkFlagRequired("file")
	task.AddCommand(bulk)
	cmd.AddCommand(task)
	var searchQuery, searchModule string
	search := &cobra.Command{Use: "search", Short: "Search tasks and design sections", Args: cobra.NoArgs, RunE: func(c *cobra.Command, args []string) error {
		dir, err := providerRoot()
		if err != nil {
			return err
		}
		service, err := provider.Open(dir)
		if err != nil {
			return err
		}
		page, err := service.Search(c.Context(), searchQuery, searchModule, limit, cursor)
		if err != nil {
			return err
		}
		return write(page)
	}}
	search.Flags().StringVar(&searchQuery, "query", "", "search text")
	search.Flags().StringVar(&searchModule, "module", "", "module ID (legacy)")
	_ = search.Flags().MarkHidden("module")
	search.Flags().StringVar(&searchModule, "iteration", "", "iteration ID")
	_ = search.MarkFlagRequired("query")
	cmd.AddCommand(search)
	cmd.AddCommand(&cobra.Command{Use: "stats", Short: "Summarize local output volume", Args: cobra.NoArgs, RunE: func(c *cobra.Command, args []string) error {
		dir, e := workspaceRoot()
		if e != nil {
			return e
		}
		stats, e := application.ReadOutputStats(context.Background(), dir)
		if e != nil {
			return e
		}
		return write(stats)
	}})
	var details bool
	statusCmd := &cobra.Command{Use: "status", Args: cobra.NoArgs, RunE: func(c *cobra.Command, args []string) error {
		dir, err := providerRoot()
		if err != nil {
			return err
		}
		service, err := provider.Open(dir)
		if err != nil {
			return err
		}
		if details {
			page, err := service.StatusDetails(c.Context(), limit, cursor)
			if err != nil {
				return err
			}
			return write(page)
		}
		summary, err := service.Status(c.Context())
		if err != nil {
			return err
		}
		return write(summary)
	}}
	statusCmd.Flags().BoolVar(&details, "details", false, "list tasks")
	cmd.AddCommand(statusCmd)
	cmd.AddCommand(&cobra.Command{Use: "validate", Args: cobra.NoArgs, RunE: func(c *cobra.Command, args []string) error {
		dir, err := providerRoot()
		if err != nil {
			return err
		}
		service, err := provider.Open(dir)
		if err != nil {
			return err
		}
		if err = service.Validate(c.Context()); err != nil {
			return err
		}
		return write(map[string]bool{"valid": true})
	}})
	if err := cmd.Execute(); err != nil {
		fmt.Fprintf(stderr, "mpcm: %s\n", err)
		code, exit := "INVALID_ARGUMENT", 2
		var syncErr *application.SyncError
		if errors.As(err, &syncErr) {
			code, exit = syncErr.Code, 6
		}
		if errors.As(err, &syncErr) {
			// 同步错误使用稳定代码供脚本判断。
		} else if errors.Is(err, application.ErrStale) {
			code, exit = "STALE_INDEX", 7
		} else if errors.Is(err, application.ErrConflict) {
			code, exit = "VERSION_CONFLICT", 4
		} else if errors.Is(err, application.ErrBudget) {
			code, exit = "CONTEXT_BUDGET_EXCEEDED", 8
		} else if errors.Is(err, application.ErrLeaseConflict) {
			code, exit = "LEASE_CONFLICT", 4
		} else if errors.Is(err, application.ErrNotReady) || errors.Is(err, application.ErrInvalidTransition) {
			code, exit = "DEPENDENCY_OR_STATE_ERROR", 5
		} else if errors.Is(err, application.ErrExists) {
			code, exit = "ALREADY_EXISTS", 2
		} else if errors.Is(err, os.ErrNotExist) {
			code, exit = "NOT_FOUND", 3
		} else {
			var pathErr *os.PathError
			if errors.As(err, &pathErr) {
				code, exit = "IO_ERROR", 6
			}
		}
		if format == "json" {
			var details any
			var budget *application.BudgetError
			if errors.As(err, &budget) {
				details = map[string]int{"required": budget.Required, "limit": budget.Limit}
			}
			var conflict *application.VersionConflict
			if errors.As(err, &conflict) {
				details = map[string]int{"currentVersion": conflict.Current}
			}
			_ = output.Write(stdout, output.Response{Error: &output.Error{Code: code, Message: err.Error(), Details: details}})
		}
		return exit
	}
	return 0
}
