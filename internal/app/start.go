package app

import (
	"fmt"
	"os"
	"time"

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
			rows, cols := startupSize(0, 0)
			paths, err := session.ResolvePaths(args[0])
			if err != nil {
				return err
			}
			running, err := session.SessionRunning(paths, args[0])
			if err == nil && running {
				return sessionExistsError(args[0])
			}
			binary, err := os.Executable()
			if err != nil {
				return err
			}
			if err := session.SpawnDaemon(binary, session.Config{
				Name:     args[0],
				Command:  args[1:],
				NoPrompt: noPrompt,
				Rows:     rows,
				Cols:     cols,
			}); err != nil {
				return err
			}
			if err := session.WaitForControlSocket(paths.SocketPath, 3*time.Second); err != nil {
				return err
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "started session %q\n", args[0])
			return err
		},
	}

	cmd.Flags().BoolVar(&noPrompt, "no-prompt", false, "disable automatic prompt marker injection")
	return cmd
}
