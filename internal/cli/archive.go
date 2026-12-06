package cli

import (
	"fmt"
	"io"
	"mpcm/internal/output"

	"github.com/spf13/cobra"
	"mpcm/internal/core"
)

func addArchiveCommands(archive *cobra.Command, s *core.Service, out io.Writer, jsonMode *bool) {
	run := func(c *cobra.Command, args []string) error {
		if err := s.ArchiveIteration(c.Context(), args[0]); err != nil {
			return err
		}
		_, err := writeMessage(out, *jsonMode, "iteration archived")
		return err
	}
	archive.Use = "archive ID"
	archive.Args = cobra.ExactArgs(1)
	archive.RunE = run
	archive.AddCommand(&cobra.Command{Use: "run ID", Args: cobra.ExactArgs(1), RunE: run})
	archive.AddCommand(&cobra.Command{Use: "show ID", Args: cobra.ExactArgs(1), RunE: func(c *cobra.Command, args []string) error {
		storage, ok := s.Storage.(core.ArchiveStorage)
		if !ok {
			return core.ErrNotConfigured
		}
		result, err := storage.GetIterationArchive(c.Context(), args[0])
		if err != nil {
			return err
		}
		return output.Write(out, *jsonMode, result)
	}})
	archive.AddCommand(&cobra.Command{Use: "lock ID", Args: cobra.ExactArgs(1), RunE: func(c *cobra.Command, args []string) error {
		if s.Coordination == nil {
			return core.ErrNotConfigured
		}
		r, err := s.Coordination.Get(c.Context(), core.IterationLockKey(args[0]))
		if err != nil {
			return err
		}
		return output.Write(out, *jsonMode, r)
	}})
	var session, actor, reason string
	var confirmed bool
	recover := &cobra.Command{Use: "recover ID", Args: cobra.ExactArgs(1), RunE: func(c *cobra.Command, args []string) error {
		if s.Coordination == nil {
			return core.ErrNotConfigured
		}
		if !confirmed || session == "" || actor == "" || reason == "" {
			return fmt.Errorf("recovery requires --session, --actor, --reason and --confirm-reconciled")
		}
		ctx := c.Context()
		key := core.IterationLockKey(args[0])
		r, err := s.Coordination.Get(ctx, key)
		if err != nil {
			return err
		}
		if r.SessionID != session {
			return fmt.Errorf("iteration lock session changed")
		}
		if r.State != "recovery_required" || r.RecoveryActor == "" {
			r, err = s.Coordination.BeginRecovery(ctx, key, session, actor, reason)
			if err != nil {
				return err
			}
		}
		if _, err = s.Coordination.CompleteRecovery(ctx, key, r.Revision); err != nil {
			return err
		}
		_, err = writeMessage(out, *jsonMode, "iteration lock recovered")
		return err
	}}
	recover.Flags().StringVar(&session, "session", "", "session from archive lock")
	recover.Flags().StringVar(&actor, "actor", "", "authorizing operator")
	recover.Flags().StringVar(&reason, "reason", "", "recovery reason")
	recover.Flags().BoolVar(&confirmed, "confirm-reconciled", false, "confirm the previous process stopped and its writes have ended and been reconciled")
	archive.AddCommand(recover)
}
