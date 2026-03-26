package app

import (
	"encoding/json"

	"github.com/spf13/cobra"

	"github.com/esar/tools/go/ptyshare/internal/session"
)

func newStatusCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "status <session>",
		Short: "Show session status",
		Args:  requireSessionArg,
		RunE: func(cmd *cobra.Command, args []string) error {
			paths, err := session.ResolvePaths(args[0])
			if err != nil {
				return err
			}
			state, err := session.QueryStatus(paths, args[0])
			if err != nil {
				meta, metaErr := session.ReadMetadata(paths.MetaPath)
				if metaErr != nil {
					return err
				}
				return json.NewEncoder(cmd.OutOrStdout()).Encode(meta)
			}
			enc := json.NewEncoder(cmd.OutOrStdout())
			enc.SetIndent("", "  ")
			return enc.Encode(state)
		},
	}
}
