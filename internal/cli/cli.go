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
	"mpcm/internal/provider/ones"
	"mpcm/internal/workspace"
	"os"
	"path/filepath"
	"regexp"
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
	// 当前选择属于代码工作区，并与 provider 及项目绑定。
	iterationProject := func(dir, name string) (string, error) {
		if name == "ones.cn" {
			cfg, err := ones.Load(dir)
			if err != nil {
				return "", err
			}
			return cfg.ProjectID, nil
		}
		cwd, err := os.Getwd()
		if err != nil {
			return "", err
		}
		state, err := workspace.Discover(root, cwd)
		if err != nil {
			return "", err
		}
		p, _, err := application.ReadProject(context.Background(), state)
		if err != nil {
			return "", err
		}
		return p.ID, nil
	}
	currentIteration := func(dir, name string) (string, error) {
		project, err := iterationProject(dir, name)
		if err != nil {
			return "", err
		}
		current, err := workspace.GetCurrentIteration(dir, name, project)
		if err != nil {
			return "", err
		}
		return current.ID, nil
	}
	setIteration := func(dir, name, project, id string) error {
		return workspace.SetCurrentIteration(dir, workspace.CurrentIteration{Provider: name, ProjectID: project, ID: id})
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
		return currentIteration(dir, "file")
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
	providerCmd.AddCommand(&cobra.Command{Use: "tools [NAME]", Short: "Inspect ONES MCP tools and their input schemas", Args: cobra.MaximumNArgs(1), RunE: func(c *cobra.Command, args []string) error {
		dir, err := providerRoot()
		if err != nil {
			return err
		}
		items, err := provider.Tools(c.Context(), dir)
		if err != nil {
			return err
		}
		if len(args) == 0 {
			return write(items)
		}
		for _, item := range items {
			if item.Name == args[0] {
				return write(item)
			}
		}
		return fmt.Errorf("MCP tool %q not found", args[0])
	}})
	providerCmd.AddCommand(&cobra.Command{Use: "projects [QUERY]", Short: "Search ONES projects (up to 50 results)", Args: cobra.MaximumNArgs(1), RunE: func(c *cobra.Command, args []string) error {
		dir, err := providerRoot()
		if err != nil {
			return err
		}
		query := ""
		if len(args) > 0 {
			query = args[0]
		}
		result, err := provider.SearchProjects(c.Context(), dir, query)
		if err != nil {
			return err
		}
		var value any
		if err := json.Unmarshal(result, &value); err != nil {
			return err
		}
		return write(value)
	}})
	providerCmd.AddCommand(&cobra.Command{Use: "iterations [QUERY]", Short: "Search iterations in the selected ONES project (up to 50 results)", Args: cobra.MaximumNArgs(1), RunE: func(c *cobra.Command, args []string) error {
		dir, err := providerRoot()
		if err != nil {
			return err
		}
		name, err := provider.Selected(dir)
		if err != nil {
			return err
		}
		if name != "ones.cn" {
			return fmt.Errorf("selected provider does not support iteration search")
		}
		query := ""
		if len(args) != 0 {
			query = args[0]
		}
		raw, err := ones.SearchSprints(c.Context(), dir, query)
		if err != nil {
			return err
		}
		var value any
		if err = json.Unmarshal(raw, &value); err != nil {
			return err
		}
		return write(value)
	}})
	providerCmd.AddCommand(&cobra.Command{Use: "iteration-tasks ID", Short: "Read all ONES iteration tasks", Args: cobra.ExactArgs(1), RunE: func(c *cobra.Command, args []string) error {
		dir, err := providerRoot()
		if err != nil {
			return err
		}
		name, err := provider.Selected(dir)
		if err != nil {
			return err
		}
		if name != "ones.cn" {
			return fmt.Errorf("ONES provider must be selected")
		}
		tasks, err := ones.SprintTasks(c.Context(), dir, args[0])
		if err != nil {
			return err
		}
		return write(map[string]any{"items": tasks})
	}})
	providerCmd.AddCommand(&cobra.Command{Use: "select-project ID", Short: "Select an ONES project for this branch", Args: cobra.ExactArgs(1), RunE: func(c *cobra.Command, args []string) error {
		dir, err := providerRoot()
		if err != nil {
			return err
		}
		if err := provider.SelectProject(c.Context(), dir, args[0]); err != nil {
			return err
		}
		return write(map[string]string{"projectID": args[0]})
	}})
	providerCmd.AddCommand(&cobra.Command{Use: "fields PROJECT-ID", Short: "Inspect ONES project fields", Args: cobra.ExactArgs(1), RunE: func(c *cobra.Command, args []string) error {
		dir, err := providerRoot()
		if err != nil {
			return err
		}
		data, err := provider.ProjectFields(c.Context(), dir, args[0])
		if err != nil {
			return err
		}
		var result any
		if err = json.Unmarshal(data, &result); err != nil {
			return err
		}
		return write(result)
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
		name, err := provider.Selected(dir)
		if err != nil {
			return err
		}
		if name == "ones.cn" && c.CommandPath() != "mpcm iteration list" && c.CommandPath() != "mpcm iteration use" && c.CommandPath() != "mpcm iteration current" && c.CommandPath() != "mpcm iteration create" && c.CommandPath() != "mpcm task list" && c.CommandPath() != "mpcm task dependency-field" && c.CommandPath() != "mpcm task dependencies" && c.CommandPath() != "mpcm task dependency-add" && c.CommandPath() != "mpcm task create" && c.CommandPath() != "mpcm task create-batch" && c.CommandPath() != "mpcm iteration design" && c.CommandPath() != "mpcm iteration bind" && c.CommandPath() != "mpcm iteration sync" && c.CommandPath() != "mpcm iteration apply-plan" && c.CommandPath() != "mpcm iteration hashes" && c.CommandPath() != "mpcm task get" && c.CommandPath() != "mpcm task workflows" && c.CommandPath() != "mpcm task context" && c.CommandPath() != "mpcm task refs-set" && c.CommandPath() != "mpcm task refs-batch" && c.CommandPath() != "mpcm task renew" && c.CommandPath() != "mpcm task transition" && c.CommandPath() != "mpcm task claim" {
			return fmt.Errorf("ONES provider is not yet connected to command %s; refusing to use local task state", c.CommandPath())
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
		p, err := application.Init(context.Background(), target, b)
		if err != nil {
			return err
		}
		return write(map[string]any{"id": p.ID})
	}}
	initCmd.Flags().StringVar(&file, "file", "", "project YAML file, or - for stdin")
	_ = initCmd.MarkFlagRequired("file")
	cmd.AddCommand(initCmd)
	readProject := func() (domain.Project, string, error) {
		cwd, err := os.Getwd()
		if err != nil {
			return domain.Project{}, "", err
		}
		dir, err := workspace.Discover(root, cwd)
		if err != nil {
			return domain.Project{}, "", err
		}
		return application.ReadProject(context.Background(), dir)
	}
	project := &cobra.Command{Use: "project", Short: "Inspect project definition"}
	project.AddCommand(&cobra.Command{Use: "info", Args: cobra.NoArgs, RunE: func(c *cobra.Command, args []string) error {
		p, digest, err := readProject()
		if err != nil {
			return err
		}
		return write(map[string]any{"id": p.ID, "name": p.Name, "objective": p.Objective, "technology": p.Technology, "constraints": p.Constraints, "hash": digest})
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
		cwd, err := os.Getwd()
		if err != nil {
			return err
		}
		dir, err := workspace.Discover(root, cwd)
		if err != nil {
			return err
		}
		p, err := application.UpdateProject(context.Background(), dir, data, expectedHash)
		if err != nil {
			return err
		}
		return write(map[string]any{"id": p.ID, "hash": application.ProjectHash(data)})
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
		name, err := provider.Selected(dir)
		if err != nil {
			return err
		}
		if name == "ones.cn" {
			items, err := ones.ListSprints(c.Context(), dir)
			if err != nil {
				return err
			}
			return write(map[string]any{"items": items, "maxResults": 50})
		}

		p, _, err := readProject()
		if err != nil {
			return err
		}
		return write(map[string]any{"items": p.Modules})
	}})
	module.AddCommand(&cobra.Command{Use: "current", Short: "Show the current iteration", Args: cobra.NoArgs, RunE: func(c *cobra.Command, args []string) error {
		dir, err := providerRoot()
		if err != nil {
			return err
		}
		name, err := provider.Selected(dir)
		if err != nil {
			return err
		}
		project, err := iterationProject(dir, name)
		if err != nil {
			return err
		}
		selected, err := workspace.GetCurrentIteration(dir, name, project)
		if err != nil {
			return err
		}
		return write(selected)
	}})
	module.AddCommand(&cobra.Command{Use: "use ID", Short: "Select the current iteration", Args: cobra.ExactArgs(1), RunE: func(c *cobra.Command, args []string) error {
		dir, err := providerRoot()
		if err != nil {
			return err
		}
		name, err := provider.Selected(dir)
		if err != nil {
			return err
		}
		project, err := iterationProject(dir, name)
		if err != nil {
			return err
		}
		if name == "ones.cn" {
			if _, err = ones.SprintDetails(c.Context(), dir, args[0]); err != nil {
				return err
			}
		} else {
			cwd, e := os.Getwd()
			if e != nil {
				return e
			}
			state, e := workspace.Discover(root, cwd)
			if e != nil {
				return e
			}
			p, _, e := application.ReadProject(c.Context(), state)
			if e != nil {
				return e
			}
			found := false
			for _, item := range p.Modules {
				if item.ID == args[0] {
					found = true
					break
				}
			}
			if !found {
				return fmt.Errorf("iteration not found: %s", args[0])
			}
		}
		if err = setIteration(dir, name, project, args[0]); err != nil {
			return err
		}
		return write(workspace.CurrentIteration{Provider: name, ProjectID: project, ID: args[0]})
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
		cwd, err := os.Getwd()
		if err != nil {
			return err
		}
		dir, err := workspace.Discover(root, cwd)
		if err != nil {
			return err
		}
		if err = application.ImportModule(context.Background(), dir, args[0], design, tasks); err != nil {
			return err
		}
		providerDir, err := providerRoot()
		if err != nil {
			return err
		}
		name, err := provider.Selected(providerDir)
		if err != nil {
			return err
		}
		project, err := iterationProject(providerDir, name)
		if err != nil {
			return err
		}
		if err = setIteration(providerDir, name, project, args[0]); err != nil {
			return fmt.Errorf("iteration imported but current selection failed: %w", err)
		}
		return write(map[string]string{"iteration": args[0]})
	}}
	importCmd.Flags().StringVar(&designFile, "design", "", "design markdown")
	importCmd.Flags().StringVar(&tasksFile, "tasks", "", "task YAML")
	_ = importCmd.MarkFlagRequired("design")
	_ = importCmd.MarkFlagRequired("tasks")
	module.AddCommand(importCmd)
	var section string
	var sections, full bool
	designCmd := &cobra.Command{Use: "design ITERATION", Args: cobra.ExactArgs(1), RunE: func(c *cobra.Command, args []string) error {
		cwd, err := os.Getwd()
		if err != nil {
			return err
		}
		providerDir, err := providerRoot()
		if err != nil {
			return err
		}
		name, err := provider.Selected(providerDir)
		if err != nil {
			return err
		}
		dir := providerDir
		if name == "ones.cn" {
			if !regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`).MatchString(args[0]) {
				return fmt.Errorf("invalid iteration ID")
			}
		} else {
			dir, err = workspace.Discover(root, cwd)
		}
		if err != nil {
			return err
		}
		result, err := application.ReadDesign(context.Background(), dir, args[0], section, sections, full)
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
		cwd, err := os.Getwd()
		if err != nil {
			return err
		}
		dir, err := workspace.Discover(root, cwd)
		if err != nil {
			return err
		}
		result, err := application.ReadModuleHashes(context.Background(), dir, args[0])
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
		cwd, err := os.Getwd()
		if err != nil {
			return err
		}
		dir, err := workspace.Discover(root, cwd)
		if err != nil {
			return err
		}
		if err = application.ReplaceDesign(context.Background(), dir, args[0], design, tasks, designHash, tasksHash); err != nil {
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
		cwd, err := os.Getwd()
		if err != nil {
			return err
		}
		dir, err := workspace.Discover(root, cwd)
		if err != nil {
			return err
		}
		if err = application.ApplyIterationPlan(c.Context(), dir, args[0], design, tasks, planDesignHash, planTasksHash); err != nil {
			return err
		}
		providerDir, e := providerRoot()
		if e != nil {
			return fmt.Errorf("plan saved but provider lookup failed: %w", e)
		}
		name, e := provider.Selected(providerDir)
		if e != nil {
			return fmt.Errorf("plan saved but provider lookup failed: %w", e)
		}
		if name == "ones.cn" {
			binding, e := application.ReadIterationBinding(c.Context(), dir, args[0])
			if e != nil && !os.IsNotExist(e) {
				return fmt.Errorf("plan saved but iteration binding failed: %w", e)
			}
			if e == nil {
				cfg, e := ones.Load(providerDir)
				if e != nil {
					return fmt.Errorf("plan saved but provider lookup failed: %w", e)
				}
				if cfg.ProjectID != binding.ProjectID {
					return fmt.Errorf("plan saved but bound ONES project differs from selected project")
				}
				remote, e := ones.SprintTasks(c.Context(), providerDir, binding.IterationID)
				if e != nil {
					return fmt.Errorf("plan saved but remote task query failed: %w", e)
				}
				ids := map[string]bool{}
				for _, item := range remote {
					ids[item.ID] = true
				}
				plan, e := domain.ParseTasks(tasks)
				if e != nil {
					return e
				}
				for _, task := range plan.Tasks {
					if ids[task.ID] && len(task.DesignRefs) > 0 {
						if e = ones.AdvanceRequirement(c.Context(), providerDir, task.ID); e != nil {
							return fmt.Errorf("plan saved but ONES planning transition failed for %s: %w", task.ID, e)
						}
					}
				}
			}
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
	createIteration := &cobra.Command{Use: "create ID", Short: "Create an iteration", Args: cobra.ExactArgs(1), RunE: func(c *cobra.Command, args []string) error {
		providerDir, err := providerRoot()
		if err != nil {
			return err
		}
		name, err := provider.Selected(providerDir)
		if err != nil {
			return err
		}
		if name == "ones.cn" {
			if iterationStart == "" {
				return fmt.Errorf("--start is required for ONES iterations")
			}
			raw, err := ones.CreateSprint(c.Context(), providerDir, iterationName, iterationStart, iterationEnd)
			if err != nil {
				return err
			}
			var v struct {
				ID string `json:"id"`
			}
			if err = json.Unmarshal(raw, &v); err != nil || v.ID == "" {
				return fmt.Errorf("remote iteration created but ID missing; query before retrying")
			}
			project, err := iterationProject(providerDir, name)
			if err != nil {
				return fmt.Errorf("remote iteration %s created but current selection failed: %w", v.ID, err)
			}
			if err = setIteration(providerDir, name, project, v.ID); err != nil {
				return fmt.Errorf("remote iteration %s created but current selection failed: %w", v.ID, err)
			}
			return write(map[string]string{"iteration": v.ID, "name": iterationName})
		}
		cwd, err := os.Getwd()
		if err != nil {
			return err
		}
		dir, err := workspace.Discover(root, cwd)
		if err != nil {
			return err
		}
		if err = application.CreateIteration(c.Context(), dir, args[0], iterationName); err != nil {
			return err
		}
		project, err := iterationProject(providerDir, name)
		if err != nil {
			return fmt.Errorf("iteration created but current selection failed: %w", err)
		}
		if err = setIteration(providerDir, name, project, args[0]); err != nil {
			return fmt.Errorf("iteration created but current selection failed: %w", err)
		}
		return write(map[string]string{"iteration": args[0], "name": iterationName})
	}}
	createIteration.Flags().StringVar(&iterationName, "name", "", "iteration name")
	createIteration.Flags().StringVar(&iterationStart, "start", "", "start date (YYYY-MM-DD)")
	createIteration.Flags().StringVar(&iterationEnd, "end", "", "end date (YYYY-MM-DD)")
	_ = createIteration.MarkFlagRequired("name")
	module.AddCommand(createIteration)
	module.AddCommand(&cobra.Command{Use: "bind ITERATION ONES-ITERATION-ID", Short: "Bind a local iteration to an ONES iteration", Args: cobra.ExactArgs(2), RunE: func(c *cobra.Command, args []string) error {
		providerDir, err := providerRoot()
		if err != nil {
			return err
		}
		name, err := provider.Selected(providerDir)
		if err != nil {
			return err
		}
		if name != "ones.cn" {
			return fmt.Errorf("ONES provider must be selected")
		}
		projectID, err := ones.SprintDetails(c.Context(), providerDir, args[1])
		if err != nil {
			return err
		}
		cwd, err := os.Getwd()
		if err != nil {
			return err
		}
		dir, err := workspace.Discover(root, cwd)
		if err != nil {
			return err
		}
		if err = application.BindIteration(c.Context(), dir, args[0], projectID, args[1]); err != nil {
			return err
		}
		return write(map[string]string{"iteration": args[0], "remoteIterationId": args[1], "projectId": projectID})
	}})
	module.AddCommand(&cobra.Command{Use: "sync ITERATION", Short: "Synchronize ONES iteration tasks without deleting local history", Args: cobra.ExactArgs(1), RunE: func(c *cobra.Command, args []string) error {
		providerDir, err := providerRoot()
		if err != nil {
			return err
		}
		name, err := provider.Selected(providerDir)
		if err != nil {
			return err
		}
		if name != "ones.cn" {
			return fmt.Errorf("ONES provider must be selected")
		}
		cwd, err := os.Getwd()
		if err != nil {
			return err
		}
		dir, err := workspace.Discover(root, cwd)
		if err != nil {
			return err
		}
		binding, err := application.ReadIterationBinding(c.Context(), dir, args[0])
		if err != nil {
			return err
		}
		cfg, err := ones.Load(providerDir)
		if err != nil {
			return err
		}
		if cfg.ProjectID != binding.ProjectID {
			return fmt.Errorf("bound ONES project differs from selected project")
		}
		tasks, err := ones.SprintTasks(c.Context(), providerDir, binding.IterationID)
		if err != nil {
			return err
		}
		if err = application.ImportRemoteTasks(c.Context(), dir, args[0], tasks); err != nil {
			return err
		}
		for _, remote := range tasks {
			local, e := application.GetTask(c.Context(), dir, remote.ID)
			if e != nil {
				return fmt.Errorf("tasks synchronized but cannot read local references: %w", e)
			}
			if len(local.Task.DesignRefs) > 0 {
				if e = ones.AdvanceRequirement(c.Context(), providerDir, remote.ID); e != nil {
					return fmt.Errorf("tasks synchronized but planning transition failed for %s: %w", remote.ID, e)
				}
			}
		}
		if err = setIteration(providerDir, name, binding.ProjectID, binding.IterationID); err != nil {
			return fmt.Errorf("synchronized but failed to save current iteration: %w", err)
		}
		return write(map[string]any{"iteration": args[0], "imported": len(tasks)})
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
		providerDir, err := providerRoot()
		if err != nil {
			return err
		}
		name, err := provider.Selected(providerDir)
		if err != nil {
			return err
		}
		if taskModule == "" {
			selected, e := currentIteration(providerDir, name)
			if e == nil {
				taskModule = selected
			} else if name == "ones.cn" {
				return e
			} else if _, statErr := os.Lstat(filepath.Join(providerDir, ".mpcm-local", "current-iteration.json")); !os.IsNotExist(statErr) {
				return e
			}
		}
		if name == "ones.cn" {

			items, err := ones.SprintTasks(c.Context(), providerDir, taskModule)
			if err != nil {
				return err
			}
			page, err := ones.PaginateTasks(items, taskModule, taskStatus, cursor, limit)
			if err != nil {
				return err
			}
			return write(page)
		}
		dir, err := workspaceRoot()
		if err != nil {
			return err
		}
		page, err := application.ListTasks(context.Background(), dir, taskModule, taskStatus, limit, cursor)
		if err != nil {
			return err
		}
		return write(page)
	}}
	list.Flags().StringVar(&taskModule, "module", "", "module ID (legacy)")
	_ = list.Flags().MarkHidden("module")
	list.Flags().StringVar(&taskModule, "iteration", "", "iteration ID")
	list.Flags().StringVar(&taskStatus, "status", "", "task status (ONES status ID when connected)")
	task.AddCommand(list)
	task.AddCommand(&cobra.Command{Use: "dependency-field ID", Short: "Configure the task association field used as dependencies", Args: cobra.ExactArgs(1), RunE: func(c *cobra.Command, args []string) error {
		dir, err := providerRoot()
		if err != nil {
			return err
		}
		name, err := provider.Selected(dir)
		if err != nil {
			return err
		}
		if name != "ones.cn" {
			return fmt.Errorf("configured task association fields require ONES")
		}
		fieldName, err := ones.ConfigureDependencyField(c.Context(), dir, args[0])
		if err != nil {
			return err
		}
		return write(map[string]string{"fieldId": args[0], "name": fieldName})
	}})
	task.AddCommand(&cobra.Command{Use: "dependencies ID", Short: "Read a task's configured dependencies", Args: cobra.ExactArgs(1), RunE: func(c *cobra.Command, args []string) error {
		dir, err := providerRoot()
		if err != nil {
			return err
		}
		name, err := provider.Selected(dir)
		if err != nil {
			return err
		}
		if name != "ones.cn" {
			return fmt.Errorf("remote dependency query requires ONES")
		}
		ids, err := ones.ReadIssueDependencies(c.Context(), dir, args[0])
		if err != nil {
			return err
		}
		return write(map[string]any{"task": args[0], "dependencies": ids})
	}})

	var dependencyID string
	dependencyAdd := &cobra.Command{Use: "dependency-add ID", Short: "Add a directional prerequisite", Args: cobra.ExactArgs(1), RunE: func(c *cobra.Command, args []string) error {
		dir, err := providerRoot()
		if err != nil {
			return err
		}
		name, err := provider.Selected(dir)
		if err != nil {
			return err
		}
		if name != "ones.cn" {
			return fmt.Errorf("dependency-add requires ONES")
		}
		ids, err := ones.AddIssueDependency(c.Context(), dir, args[0], dependencyID)
		if err != nil {
			return err
		}
		return write(map[string]any{"task": args[0], "dependencies": ids})
	}}
	dependencyAdd.Flags().StringVar(&dependencyID, "depends-on", "", "prerequisite task ID")
	_ = dependencyAdd.MarkFlagRequired("depends-on")
	task.AddCommand(dependencyAdd)
	var createTitle, createDescription, createParent, createIterationID string
	createTask := &cobra.Command{Use: "create", Short: "Create a task in the selected provider", Args: cobra.NoArgs, RunE: func(c *cobra.Command, args []string) error {
		dir, err := providerRoot()
		if err != nil {
			return err
		}
		name, err := provider.Selected(dir)
		if err != nil {
			return err
		}
		if name != "ones.cn" {
			return fmt.Errorf("task create is not yet supported by the file provider")
		}
		if createIterationID == "" {
			createIterationID, err = currentIteration(dir, name)
			if err != nil {
				return err
			}
		}
		raw, err := ones.CreateIssue(c.Context(), dir, createIterationID, createTitle, createDescription, createParent)
		if err != nil {
			return err
		}
		var v any
		if err = json.Unmarshal(raw, &v); err != nil {
			return err
		}
		return write(v)
	}}
	createTask.Flags().StringVar(&createIterationID, "iteration", "", "remote iteration ID")
	createTask.Flags().StringVar(&createTitle, "title", "", "task title")
	createTask.Flags().StringVar(&createDescription, "description", "", "task description")
	createTask.Flags().StringVar(&createParent, "parent", "", "parent task ID")
	_ = createTask.MarkFlagRequired("title")
	task.AddCommand(createTask)
	var batchPlanFile, batchReceipt, batchIteration string
	createBatch := &cobra.Command{Use: "create-batch", Short: "Create remote tasks from a local task plan", Args: cobra.NoArgs, RunE: func(c *cobra.Command, args []string) error {
		dir, err := providerRoot()
		if err != nil {
			return err
		}
		name, err := provider.Selected(dir)
		if err != nil {
			return err
		}
		if name != "ones.cn" {
			return fmt.Errorf("task create-batch requires a connected provider")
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
		if batchIteration == "" {
			batchIteration, err = currentIteration(dir, name)
			if err != nil {
				return err
			}
		}
		result, err := ones.BatchCreateTasks(c.Context(), dir, batchIteration, batchReceipt, data)
		if err != nil {
			return fmt.Errorf("%w (receipt: %s)", err, batchReceipt)
		}
		return write(result)
	}}
	createBatch.Flags().StringVar(&batchPlanFile, "file", "", "task plan YAML file")
	createBatch.Flags().StringVar(&batchIteration, "iteration", "", "remote iteration ID")
	createBatch.Flags().StringVar(&batchReceipt, "receipt", "", "persistent creation receipt path")
	for _, flag := range []string{"file", "receipt"} {
		_ = createBatch.MarkFlagRequired(flag)
	}
	task.AddCommand(createBatch)

	task.AddCommand(&cobra.Command{Use: "get ID", Args: cobra.ExactArgs(1), RunE: func(c *cobra.Command, args []string) error {
		providerDir, err := providerRoot()
		if err != nil {
			return err
		}
		name, err := provider.Selected(providerDir)
		if err != nil {
			return err
		}
		if name == "ones.cn" {
			item, err := provider.Issue(c.Context(), providerDir, args[0])
			if err != nil {
				return err
			}
			// ONES 描述中的历史引用不再是权威来源。
			item.DesignRefs = nil
			item.HasDesignRefs = false
			if cwd, e := os.Getwd(); e == nil {
				if state, e := workspace.Discover(root, cwd); e == nil {
					if local, e := application.GetTask(c.Context(), state, args[0]); e == nil {
						item.DesignRefs = []ones.DesignRef{}
						for _, ref := range local.Task.DesignRefs {
							item.DesignRefs = append(item.DesignRefs, ones.DesignRef{Module: ref.Module, Section: ref.Section})
						}
						item.HasDesignRefs = len(item.DesignRefs) > 0
					}
				}
			}
			return write(item)
		}
		dir, err := workspaceRoot()
		if err != nil {
			return err
		}
		result, err := application.GetTask(context.Background(), dir, args[0])
		if err != nil {
			return err
		}
		return write(result)
	}})
	task.AddCommand(&cobra.Command{Use: "workflows ID", Short: "Inspect available ONES workflows", Args: cobra.ExactArgs(1), RunE: func(c *cobra.Command, args []string) error {
		dir, err := providerRoot()
		if err != nil {
			return err
		}
		name, err := provider.Selected(dir)
		if err != nil {
			return err
		}
		if name != "ones.cn" {
			return fmt.Errorf("workflows requires ONES provider")
		}
		raw, err := provider.IssueWorkflows(c.Context(), dir, args[0])
		if err != nil {
			return err
		}
		var result any
		if err = json.Unmarshal(raw, &result); err != nil {
			return err
		}
		return write(result)
	}})
	var refsFile string
	refsSet := &cobra.Command{Use: "refs-set ID", Short: "Update local task design references", Args: cobra.ExactArgs(1), RunE: func(c *cobra.Command, args []string) error {
		dir, err := providerRoot()
		if err != nil {
			return err
		}
		name, err := provider.Selected(dir)
		if err != nil {
			return err
		}
		if name != "ones.cn" {
			return fmt.Errorf("refs-set requires ONES provider")
		}
		var r io.Reader
		if refsFile == "-" {
			r = c.InOrStdin()
		} else {
			f, err := os.Open(refsFile)
			if err != nil {
				return err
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
		var refs []ones.DesignRef
		if err = json.Unmarshal(data, &refs); err != nil || refs == nil {
			return fmt.Errorf("reference file must be a JSON array")
		}
		cwd, err := os.Getwd()
		if err != nil {
			return err
		}
		state, err := workspace.Discover(root, cwd)
		if err != nil {
			return err
		}
		local := make([]domain.DesignRef, 0, len(refs))
		for _, ref := range refs {
			local = append(local, domain.DesignRef{Module: ref.Module, Section: ref.Section})
		}
		if err = application.SetTaskRefs(c.Context(), state, args[0], local); err != nil {
			return err
		}
		if len(local) > 0 {
			if err = ones.AdvanceRequirement(c.Context(), dir, args[0]); err != nil {
				return fmt.Errorf("local references saved but ONES planning transition failed: %w", err)
			}
		}
		return write(map[string]any{"task": args[0], "refs": local})
	}}
	refsSet.Flags().StringVar(&refsFile, "file", "", "JSON design references file or -")
	_ = refsSet.MarkFlagRequired("file")
	task.AddCommand(refsSet)
	var batchRefsFile string
	refsBatch := &cobra.Command{Use: "refs-batch", Short: "Update local task design references in a batch", Args: cobra.NoArgs, RunE: func(c *cobra.Command, args []string) error {
		dir, err := providerRoot()
		if err != nil {
			return err
		}
		name, err := provider.Selected(dir)
		if err != nil {
			return err
		}
		if name != "ones.cn" {
			return fmt.Errorf("refs-batch requires ONES provider")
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
		var updates []ones.RefsUpdate
		if err = json.Unmarshal(data, &updates); err != nil {
			return err
		}
		cwd, err := os.Getwd()
		if err != nil {
			return err
		}
		state, err := workspace.Discover(root, cwd)
		if err != nil {
			return err
		}
		local := make([]application.TaskRefsUpdate, 0, len(updates))
		for _, update := range updates {
			refs := make([]domain.DesignRef, 0, len(update.Refs))
			if update.Refs == nil {
				return fmt.Errorf("refs must be an array")
			}
			for _, ref := range update.Refs {
				refs = append(refs, domain.DesignRef{Module: ref.Module, Section: ref.Section})
			}
			local = append(local, application.TaskRefsUpdate{ID: update.ID, Refs: refs})
		}
		if err = application.SetTaskRefsBatch(c.Context(), state, local); err != nil {
			return err
		}
		for _, update := range local {
			if len(update.Refs) > 0 {
				if err = ones.AdvanceRequirement(c.Context(), dir, update.ID); err != nil {
					return fmt.Errorf("local references saved but ONES planning transition failed for %s: %w", update.ID, err)
				}
			}
		}
		return write(map[string]any{"updated": len(local)})
	}}
	refsBatch.Flags().StringVar(&batchRefsFile, "file", "", "JSON reference update array")
	_ = refsBatch.MarkFlagRequired("file")
	task.AddCommand(refsBatch)
	var nextModule string
	next := &cobra.Command{Use: "next", Args: cobra.NoArgs, RunE: func(c *cobra.Command, args []string) error {
		dir, err := workspaceRoot()
		if err != nil {
			return err
		}
		if nextModule == "" {
			nextModule, err = defaultLocalIteration()
			if err != nil {
				return err
			}
		}
		nextLimit := limit
		if !c.Flags().Changed("limit") && !c.InheritedFlags().Changed("limit") {
			nextLimit = 1
		}
		items, err := application.NextTasks(context.Background(), dir, nextModule, nextLimit)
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
	var claimWorkflow string
	var forceClaim bool
	var lease time.Duration
	var expectedVersion int
	var transitionWorkflow string
	transition := &cobra.Command{Use: "transition ID", Short: "Execute an ONES workflow", Args: cobra.ExactArgs(1), RunE: func(c *cobra.Command, args []string) error {
		dir, err := providerRoot()
		if err != nil {
			return err
		}
		name, err := provider.Selected(dir)
		if err != nil {
			return err
		}
		if name != "ones.cn" {
			return fmt.Errorf("transition requires ONES provider")
		}
		result, err := ones.TransitionByWorkflow(c.Context(), dir, args[0], transitionWorkflow)
		if err != nil {
			return err
		}
		return write(result)
	}}
	transition.Flags().StringVar(&transitionWorkflow, "workflow", "", "executable workflow ID")
	_ = transition.MarkFlagRequired("workflow")
	task.AddCommand(transition)
	claim := &cobra.Command{Use: "claim ID", Args: cobra.ExactArgs(1), RunE: func(c *cobra.Command, args []string) error {
		providerDir, err := providerRoot()
		if err != nil {
			return err
		}
		name, err := provider.Selected(providerDir)
		if err != nil {
			return err
		}
		if name == "ones.cn" {
			if c.Flags().Changed("lease") {
				return fmt.Errorf("ONES tasks do not use leases")
			}
			change, err := ones.ClaimByStatus(c.Context(), providerDir, args[0], claimWorkflow, forceClaim)
			if err != nil {
				return err
			}
			return write(change)
		}
		if claimWorkflow != "" || forceClaim {
			return fmt.Errorf("--workflow and --force are only supported by ONES provider")
		}
		if actor == "" {
			return fmt.Errorf("--actor is required for the file provider")
		}
		dir, err := workspaceRoot()
		if err != nil {
			return err
		}
		change, err := application.Claim(context.Background(), dir, args[0], actor, lease)
		if err != nil {
			return err
		}
		return write(change)
	}}
	claim.Flags().StringVar(&actor, "actor", "", "actor ID")
	claim.Flags().DurationVar(&lease, "lease", 30*time.Minute, "lease duration")
	claim.Flags().StringVar(&claimWorkflow, "workflow", "", "ONES workflow ID to enter development")
	claim.Flags().BoolVar(&forceClaim, "force", false, "force claim an in-progress ONES task")
	task.AddCommand(claim)
	var assignee string
	assign := &cobra.Command{Use: "assign ID", Short: "Set or clear the assignee of a pending task", Args: cobra.ExactArgs(1), RunE: func(c *cobra.Command, args []string) error {
		dir, err := workspaceRoot()
		if err != nil {
			return err
		}
		if err = application.AssignTask(context.Background(), dir, args[0], assignee); err != nil {
			return err
		}
		return write(map[string]string{"task": args[0], "assignee": assignee})
	}}
	assign.Flags().StringVar(&assignee, "user", "", "user ID (empty clears the assignee)")
	_ = assign.MarkFlagRequired("user")
	task.AddCommand(assign)
	renew := &cobra.Command{Use: "renew ID", Args: cobra.ExactArgs(1), RunE: func(c *cobra.Command, args []string) error {
		providerDir, err := providerRoot()
		if err != nil {
			return err
		}
		name, err := provider.Selected(providerDir)
		if err != nil {
			return err
		}
		if name == "ones.cn" {
			return fmt.Errorf("ONES remote leases have been removed")
		}
		dir, err := workspaceRoot()
		if err != nil {
			return err
		}
		change, err := application.Renew(context.Background(), dir, args[0], actor, session, expectedVersion, lease)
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
		dir, err := workspaceRoot()
		if err != nil {
			return err
		}
		change, err := application.RecoverTask(context.Background(), dir, args[0], actor, reason)
		if err != nil {
			return err
		}
		return write(change)
	}}
	recoverCmd.Flags().StringVar(&actor, "actor", "", "actor ID")
	recoverCmd.Flags().StringVar(&reason, "reason", "", "recovery reason")
	_ = recoverCmd.MarkFlagRequired("actor")
	_ = recoverCmd.MarkFlagRequired("reason")
	task.AddCommand(recoverCmd)
	var updateStatus, updateActor, updateReason, updateSession, evidenceFile string
	var updateVersion int
	taskUpdate := &cobra.Command{Use: "update ID", Args: cobra.ExactArgs(1), RunE: func(c *cobra.Command, args []string) error {
		dir, err := workspaceRoot()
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
		changes, err := application.UpdateTasks(context.Background(), dir, []application.UpdateRequest{{ID: args[0], Status: updateStatus, Version: updateVersion, Actor: updateActor, SessionID: updateSession, Reason: updateReason, Evidence: evidence}})
		if err != nil {
			return err
		}
		return write(changes[0])
	}}
	taskUpdate.Flags().StringVar(&updateStatus, "status", "", "new status")
	taskUpdate.Flags().StringVar(&updateActor, "actor", "", "actor ID")
	taskUpdate.Flags().StringVar(&updateSession, "session", "", "session ID returned by claim")
	taskUpdate.Flags().StringVar(&updateReason, "reason", "", "transition reason")
	taskUpdate.Flags().StringVar(&evidenceFile, "evidence-file", "", "evidence YAML")
	taskUpdate.Flags().IntVar(&updateVersion, "expected-version", 0, "current version")
	for _, f := range []string{"status", "actor", "expected-version"} {
		_ = taskUpdate.MarkFlagRequired(f)
	}
	task.AddCommand(taskUpdate)
	var maxTokens int
	var manifestFile string
	var reuseKnown bool
	contextCmd := &cobra.Command{Use: "context ID", Args: cobra.ExactArgs(1), RunE: func(c *cobra.Command, args []string) error {
		providerDir, err := providerRoot()
		if err != nil {
			return err
		}
		name, err := provider.Selected(providerDir)
		if err != nil {
			return err
		}
		if name == "ones.cn" {
			if manifestFile != "" || reuseKnown {
				return fmt.Errorf("ONES provider 暂不支持增量上下文")
			}
			data, err := provider.IssueContext(c.Context(), providerDir, args[0], maxTokens)
			if err != nil {
				return err
			}
			return write(data)
		}
		dir, err := workspaceRoot()
		if err != nil {
			return err
		}
		if (manifestFile != "") != reuseKnown {
			return fmt.Errorf("--known-manifest and --reuse-known must be provided together")
		}
		var known map[string]string
		if manifestFile != "" {
			f, e := os.Open(manifestFile)
			if e != nil {
				return e
			}
			defer f.Close()
			known, e = application.ReadManifest(f)
			if e != nil {
				return e
			}
		}
		data, err := application.BuildContextIncremental(context.Background(), dir, args[0], maxTokens, known)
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
		dir, err := workspaceRoot()
		if err != nil {
			return err
		}
		changes, err := application.UpdateTasks(context.Background(), dir, updates)
		if err != nil {
			return err
		}
		return write(map[string]any{"items": changes})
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
		dir, e := workspaceRoot()
		if e != nil {
			return e
		}
		if searchModule == "" {
			searchModule, e = defaultLocalIteration()
			if e != nil {
				return e
			}
		}
		page, e := application.Search(context.Background(), dir, searchQuery, searchModule, limit, cursor)
		if e != nil {
			return e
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
		dir, err := workspaceRoot()
		if err != nil {
			return err
		}
		if details {
			page, err := application.ListTasks(context.Background(), dir, "", "", limit, cursor)
			if err != nil {
				return err
			}
			return write(page)
		}
		result, err := application.Status(context.Background(), dir)
		if err != nil {
			return err
		}
		return write(result)
	}}
	statusCmd.Flags().BoolVar(&details, "details", false, "list tasks")
	cmd.AddCommand(statusCmd)
	cmd.AddCommand(&cobra.Command{Use: "validate", Args: cobra.NoArgs, RunE: func(c *cobra.Command, args []string) error {
		cwd, err := os.Getwd()
		if err != nil {
			return err
		}
		dir, err := workspace.Discover(root, cwd)
		if err != nil {
			return err
		}
		if err = application.Validate(context.Background(), dir); err != nil {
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
