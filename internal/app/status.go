package app

import (
	"encoding/json"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/gurucoyote/remu/internal/session"
)

func newStatusCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "status [session]",
		Short: "Show session status",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			sessionName, err := resolveSessionArg(args)
			if err != nil {
				return err
			}
			paths, err := session.ResolvePaths(sessionName)
			if err != nil {
				return err
			}
			state, err := session.QueryStatus(paths, sessionName)
			if err != nil {
				meta, metaErr := session.ReadMetadata(paths.MetaPath)
				if metaErr != nil {
					return fmt.Errorf("%w: %s", session.ErrSessionNotRunning, sessionName)
				}
				return json.NewEncoder(cmd.OutOrStdout()).Encode(meta)
			}
			enc := json.NewEncoder(cmd.OutOrStdout())
			enc.SetIndent("", "  ")
			return enc.Encode(state)
		},
	}
}
