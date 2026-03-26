package app

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/esar/tools/go/ptyshare/internal/session"
)

func newStartCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "start <session> [cmd...]",
		Short: "Create a detached session",
		Args:  requireSessionArg,
		RunE: func(cmd *cobra.Command, args []string) error {
			binary, err := os.Executable()
			if err != nil {
				return err
			}
			if err := session.SpawnDaemon(binary, session.Config{
				Name:    args[0],
				Command: args[1:],
			}); err != nil {
				return err
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "started session %q\n", args[0])
			return err
		},
	}
}
