// Package cli 将 Shell 命令映射到后端无关的应用服务。
package cli

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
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
	"mpcm/internal/providerconfig"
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
	root.PersistentPreRunE = func(c *cobra.Command, args []string) error {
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
		return nil
	}
	providers := &cobra.Command{Use: "provider", Short: "Configure providers"}
	root.AddCommand(providers)
	for _, kind := range []string{"task", "coordination", "storage"} {
		kind := kind
		group := &cobra.Command{Use: kind + " [command]", DisableFlagParsing: true, Annotations: map[string]string{"provider-connect": "true"}, RunE: func(c *cobra.Command, args []string) error {
			if len(args) > 0 && args[0] == "connect" {
				if len(args) < 2 {
					return fmt.Errorf("usage: mpcm provider %s connect NAME [provider options]", kind)
				}
				if args[1] == "--help" || args[1] == "-h" {
					_, err := fmt.Fprintf(out, "Usage: mpcm provider %s connect NAME [provider options]\n", kind)
					return err
				}
				if err := providerconfig.Connect(c.Context(), kind, args[1], args[2:], in, out); err != nil {
					if errors.Is(err, flag.ErrHelp) {
						return nil
					}
					return err
				}
				_, err := fmt.Fprintf(out, "%s provider connected: %s\n", kind, args[1])
				return err
			}
			return providerconfig.Command(c.Context(), kind, args, in, out)
		}}
		providers.AddCommand(group)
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
	var version, credential string
	var fence uint64
	var refs []string
	ref := &cobra.Command{Use: "refs ID", Args: cobra.ExactArgs(1), RunE: func(c *cobra.Command, a []string) error {
		v, e := s.SetRefs(c.Context(), a[0], version, refs, credential, fence)
		if e != nil {
			return e
		}
		return printTask(v)
	}}
	ref.Flags().StringVar(&credential, "credential", "", "lease credential")
	ref.Flags().Uint64Var(&fence, "fence", 0, "lease fencing token")
	ref.Flags().StringVar(&version, "version", "", "expected task version")
	ref.Flags().StringArrayVar(&refs, "ref", nil, "design section ID, repeatable")
	task.AddCommand(ref)
	var actor, expected, from, to string
	tr := &cobra.Command{Use: "transition ID", Short: "Change task status under a lease", Args: cobra.ExactArgs(1), RunE: func(c *cobra.Command, a []string) error {
		v, e := s.Transition(c.Context(), core.Transition{TaskID: a[0], ExpectedVersion: expected, Actor: actor, From: from, To: to}, credential, fence)
		if e != nil {
			return e
		}
		return printTask(v)
	}}
	tr.Flags().StringVar(&credential, "credential", "", "lease credential")
	tr.Flags().Uint64Var(&fence, "fence", 0, "lease fencing token")
	tr.Flags().StringVar(&actor, "actor", "", "actor identity")
	tr.Flags().StringVar(&expected, "version", "", "expected version")
	tr.Flags().StringVar(&from, "from", "", "expected status")
	tr.Flags().StringVar(&to, "to", "", "new status")
	task.AddCommand(tr)
	lease := &cobra.Command{Use: "lease", Short: "Manage task leases"}
	task.AddCommand(lease)
	lease.AddCommand(&cobra.Command{Use: "get ID", Args: cobra.ExactArgs(1), RunE: func(c *cobra.Command, a []string) error {
		if s.Coordination == nil {
			return core.ErrNotConfigured
		}
		r, err := s.Coordination.Get(c.Context(), a[0])
		if err != nil {
			return err
		}
		return json.NewEncoder(out).Encode(r)
	}})
	var session, recoveryActor, reason string
	var confirmed bool
	recoverCmd := &cobra.Command{Use: "recover ID", Short: "Revoke an expired session and start recovery", Args: cobra.ExactArgs(1), RunE: func(c *cobra.Command, a []string) error {
		if s.Coordination == nil {
			return core.ErrNotConfigured
		}
		if !confirmed {
			return fmt.Errorf("--confirm-stopped is required after verifying the agent has stopped")
		}
		r, err := s.Coordination.BeginRecovery(c.Context(), a[0], session, recoveryActor, reason)
		if err != nil {
			return err
		}
		return json.NewEncoder(out).Encode(r)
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
		if s.Coordination == nil {
			return core.ErrNotConfigured
		}
		r, err := s.Coordination.Renew(c.Context(), a[0], renewOwner, renewSession, generation, ttl)
		if err != nil {
			return err
		}
		return json.NewEncoder(out).Encode(r)
	}}
	renew.Flags().StringVar(&renewOwner, "owner", "", "lease owner")
	renew.Flags().StringVar(&renewSession, "credential", "", "lease credential")
	renew.Flags().Uint64Var(&generation, "fence", 0, "lease fencing token")
	renew.Flags().DurationVar(&ttl, "ttl", time.Minute, "lease duration")
	lease.AddCommand(renew)
	var claimOwner string
	var claimTTL time.Duration
	claim := &cobra.Command{Use: "claim ID", Args: cobra.ExactArgs(1), RunE: func(c *cobra.Command, a []string) error {
		if s.Coordination == nil {
			return core.ErrNotConfigured
		}
		if _, err := s.Get(c.Context(), a[0]); err != nil {
			return err
		}
		var b [32]byte
		if _, err := rand.Read(b[:]); err != nil {
			return err
		}
		secret := hex.EncodeToString(b[:])
		r, err := s.Coordination.Acquire(c.Context(), a[0], claimOwner, secret, claimTTL)
		if err != nil {
			return err
		}
		return json.NewEncoder(out).Encode(map[string]any{"credential": secret, "fence": r.Generation, "expires_at": r.ExpiresAt})
	}}
	claim.Flags().StringVar(&claimOwner, "owner", "", "lease owner")
	claim.Flags().DurationVar(&claimTTL, "ttl", time.Minute, "lease duration")
	lease.AddCommand(claim)
	var releaseOwner, releaseCredential string
	var releaseFence uint64
	release := &cobra.Command{Use: "release ID", Args: cobra.ExactArgs(1), RunE: func(c *cobra.Command, a []string) error {
		if s.Coordination == nil {
			return core.ErrNotConfigured
		}
		r, err := s.Coordination.Release(c.Context(), a[0], releaseOwner, releaseCredential, releaseFence)
		if err != nil {
			return err
		}
		return json.NewEncoder(out).Encode(r)
	}}
	release.Flags().StringVar(&releaseOwner, "owner", "", "lease owner")
	release.Flags().StringVar(&releaseCredential, "credential", "", "lease credential")
	release.Flags().Uint64Var(&releaseFence, "fence", 0, "fencing token")
	lease.AddCommand(release)
	var checked bool
	finish := &cobra.Command{Use: "finish-recovery ID", Args: cobra.ExactArgs(1), RunE: func(c *cobra.Command, a []string) error {
		if s.Coordination == nil {
			return core.ErrNotConfigured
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
		return json.NewEncoder(out).Encode(r)
	}}
	finish.Flags().BoolVar(&checked, "confirm-reconciled", false, "confirm old writes have ended and task state is reconciled")
	lease.AddCommand(finish)

	if e := root.Execute(); e != nil {
		fmt.Fprintln(errOut, "mpcm:", e)
		return 1
	}
	return 0
}
