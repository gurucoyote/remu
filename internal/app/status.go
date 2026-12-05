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
			meta, err := session.ReadMetadata(paths.MetaPath)
			if err != nil {
				return fmt.Errorf("%w: %s", session.ErrSessionNotRunning, sessionName)
			}
			info := buildSessionInfo(sessionName, meta, live)

			if asJSON {
				enc := json.NewEncoder(cmd.OutOrStdout())
				enc.SetIndent("", "  ")
				return enc.Encode(info)
			}
			_, err = fmt.Fprintln(cmd.OutOrStdout(), sessionInfoText(info))
			return err
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "print the versioned session schema")
	return cmd
}
