package app

import (
	"encoding/json"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/gurucoyote/remu/internal/protocol"
	"github.com/gurucoyote/remu/internal/session"
)

func newStatusCmd() *cobra.Command {
	var asJSON bool

	cmd := &cobra.Command{
		Use:   "status [session]",
		Short: "Show session status",
		Long: "Prints one readable line per fact. With --json it prints the\n" +
			"versioned schema from planning/agent-json-v1.md.",
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			sessionName, err := resolveSessionArg(args)
			if err != nil {
				return err
			}
			paths, err := session.ResolvePaths(sessionName)
			if err != nil {
				return err
			}

			var live *protocol.Status
			if state, err := session.QueryStatus(paths, sessionName); err == nil {
				live = &state
			}
			meta, metaErr := session.ReadMetadata(paths.MetaPath)
			if metaErr != nil && live == nil {
				// Name the address: a forwarded socket that points nowhere looks
				// like a missing session otherwise.
				return fmt.Errorf("%w: %s (no metadata at %s, socket %s)", session.ErrSessionNotRunning, sessionName, paths.MetaPath, paths.SocketPath)
			}
			info := buildSessionInfo(sessionName, meta, live)

			if asJSON {
				enc := json.NewEncoder(cmd.OutOrStdout())
				enc.SetIndent("", "  ")
				if err := enc.Encode(info); err != nil {
					return err
				}
				if info.DaemonGone {
					return &ExitError{Code: ExitCodeSessionMissing}
				}
				return nil
			}
			if _, err = fmt.Fprintln(cmd.OutOrStdout(), sessionInfoText(info)); err != nil {
				return err
			}
			if info.DaemonGone {
				// The line above says what happened; the exit status says the
				// session is not usable, so an agent does not wait on it.
				return &ExitError{Code: ExitCodeSessionMissing}
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "print the versioned session schema")
	return cmd
}
