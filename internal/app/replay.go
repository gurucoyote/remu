package app

import (
	"io"
	"os"

	"github.com/spf13/cobra"

	"github.com/esar/tools/go/ptyshare/internal/session"
)

func newReplayCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "replay <session>",
		Short: "Replay or dump recorded session output",
		Args:  requireSessionArg,
		RunE: func(cmd *cobra.Command, args []string) error {
			paths, err := session.ResolvePaths(args[0])
			if err != nil {
				return err
			}
			f, err := os.Open(paths.RecordPath)
			if err != nil {
				return err
			}
			defer f.Close()
			_, err = io.Copy(cmd.OutOrStdout(), f)
			return err
		},
	}
}
