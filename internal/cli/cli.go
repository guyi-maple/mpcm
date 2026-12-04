// Package cli 将 Shell 命令映射到后端无关的应用服务。
package cli

import (
	"fmt"
	"io"
	"os"
	"sort"
	"strconv"
	"strings"

	"github.com/spf13/cobra"
	"mpcm/internal/core"
	"mpcm/internal/testprovider"
)

const Version = "0.2.0-dev"

func Execute(args []string, out, errOut io.Writer) int {
	return ExecuteWithService(args, os.Stdin, out, errOut, core.Service{})
}
func ExecuteWithService(args []string, in io.Reader, out, errOut io.Writer, s core.Service) int {
	root := &cobra.Command{Use: "mpcm", Short: "Design and task workflow", SilenceErrors: true, SilenceUsage: true}
	root.SetArgs(args)
	root.SetIn(in)
	root.SetOut(out)
	root.SetErr(errOut)
	var testState string
	root.PersistentFlags().StringVar(&testState, "test-state", "", "test-only state file shared between commands")
	root.PersistentPreRunE = func(c *cobra.Command, args []string) error {
		if testState != "" {
			s = testprovider.New(testState)
		}
		return nil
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
		_, e := fmt.Fprintf(out, "id: %s\ntitle: %s\nstatus: %s\nversion: %s\ndesign-refs: %s\ndescription:\n%s\n", t.ID, t.Title, t.Status, t.Version, strings.Join(t.DesignRefs, ", "), t.Description)
		return e
	}
	root.AddCommand(&cobra.Command{Use: "version", Args: cobra.NoArgs, RunE: func(*cobra.Command, []string) error { _, e := fmt.Fprintln(out, Version); return e }})
	design := &cobra.Command{Use: "design", Short: "Read or replace design"}
	root.AddCommand(design)
	design.AddCommand(&cobra.Command{Use: "get", Args: cobra.NoArgs, RunE: func(c *cobra.Command, _ []string) error {
		d, e := s.Design(c.Context())
		if e != nil {
			return e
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
			return fmt.Errorf("--overview is required")
		}
		d := core.Design{Sections: map[string]string{}}
		var e error
		d.Overview, e = read(overview)
		if e != nil {
			return e
		}
		stdinUsed := overview == "-"
		for _, item := range sectionFiles {
			id, path, ok := strings.Cut(item, "=")
			if !ok || id == "" || path == "" {
				return fmt.Errorf("section must be ID=FILE")
			}
			if _, exists := d.Sections[id]; exists {
				return fmt.Errorf("duplicate section %q", id)
			}
			if path == "-" && stdinUsed {
				return fmt.Errorf("stdin can only be used once")
			}
			stdinUsed = stdinUsed || path == "-"
			d.Sections[id], e = read(path)
			if e != nil {
				return e
			}
		}
		if e = s.SaveDesign(c.Context(), d); e != nil {
			return e
		}
		_, e = fmt.Fprintln(out, "design saved")
		return e
	}}
	put.Flags().StringVar(&overview, "overview", "", "overview file, or - for stdin")
	put.Flags().StringArrayVar(&sectionFiles, "section", nil, "section ID=FILE, repeatable")
	design.AddCommand(put)
	task := &cobra.Command{Use: "task", Short: "Manage tasks"}
	root.AddCommand(task)
	task.AddCommand(&cobra.Command{Use: "list", Args: cobra.NoArgs, RunE: func(c *cobra.Command, _ []string) error {
		v, e := s.List(c.Context())
		if e != nil {
			return e
		}
		for _, t := range v {
			if _, e = fmt.Fprintf(out, "%s\t%s\t%s\t%s\n", t.ID, t.Status, t.Version, strconv.Quote(t.Title)); e != nil {
				return e
			}
		}
		return nil
	}})
	task.AddCommand(&cobra.Command{Use: "get ID", Args: cobra.ExactArgs(1), RunE: func(c *cobra.Command, a []string) error {
		v, e := s.Get(c.Context(), a[0])
		if e != nil {
			return e
		}
		return printTask(v)
	}})
	task.AddCommand(&cobra.Command{Use: "context ID", Args: cobra.ExactArgs(1), RunE: func(c *cobra.Command, a []string) error {
		v, e := s.Context(c.Context(), a[0])
		if e != nil {
			return e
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
	var title, description string
	create := &cobra.Command{Use: "create", Short: "Create a task; description reads a file or stdin", Args: cobra.NoArgs, RunE: func(c *cobra.Command, _ []string) error {
		var d string
		var e error
		if description != "" {
			d, e = read(description)
			if e != nil {
				return e
			}
		}
		v, e := s.Create(c.Context(), core.Task{Title: title, Description: d})
		if e != nil {
			return e
		}
		return printTask(v)
	}}
	create.Flags().StringVar(&title, "title", "", "task title")
	create.Flags().StringVar(&description, "description", "", "description file, or - for stdin")
	task.AddCommand(create)
	var version string
	var refs []string
	ref := &cobra.Command{Use: "refs ID", Args: cobra.ExactArgs(1), RunE: func(c *cobra.Command, a []string) error {
		v, e := s.SetRefs(c.Context(), a[0], version, refs)
		if e != nil {
			return e
		}
		return printTask(v)
	}}
	ref.Flags().StringVar(&version, "version", "", "expected task version")
	ref.Flags().StringArrayVar(&refs, "ref", nil, "design section ID, repeatable")
	task.AddCommand(ref)
	var actor, expected, from, to string
	tr := &cobra.Command{Use: "transition ID", Short: "Atomically change task status", Args: cobra.ExactArgs(1), RunE: func(c *cobra.Command, a []string) error {
		v, e := s.Transition(c.Context(), core.Transition{TaskID: a[0], ExpectedVersion: expected, Actor: actor, From: from, To: to})
		if e != nil {
			return e
		}
		return printTask(v)
	}}
	tr.Flags().StringVar(&actor, "actor", "", "actor identity")
	tr.Flags().StringVar(&expected, "version", "", "expected version")
	tr.Flags().StringVar(&from, "from", "", "expected status")
	tr.Flags().StringVar(&to, "to", "", "new status")
	task.AddCommand(tr)
	if e := root.Execute(); e != nil {
		fmt.Fprintln(errOut, "mpcm:", e)
		return 1
	}
	return 0
}
