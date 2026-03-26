package app

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/esar/tools/go/ptyshare/internal/session"
)

func newStartCmd() *cobra.Command {
	var noPrompt bool

	cmd := &cobra.Command{
		Use:   "start <session> [cmd...]",
		Short: "Create a detached session",
		Args:  requireSessionArg,
		RunE: func(cmd *cobra.Command, args []string) error {
			binary, err := os.Executable()
			if err != nil {
				return err
			}
			if err := session.SpawnDaemon(binary, session.Config{
				Name:     args[0],
				Command:  args[1:],
				NoPrompt: noPrompt,
			}); err != nil {
				return err
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "started session %q\n", args[0])
			return err
		},
	}

	cmd.Flags().BoolVar(&noPrompt, "no-prompt", false, "disable automatic prompt marker injection")
	return cmd
}
