package app

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/esar/tools/go/ptyshare/internal/session"
)

func newRemoveCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "rm <session>",
		Short: "Remove a stopped session completely",
		Args:  requireSessionArg,
		RunE: func(cmd *cobra.Command, args []string) error {
			sessionName := args[0]
			paths, err := session.ResolvePaths(sessionName)
			if err != nil {
				return err
			}
			running, err := session.SessionRunning(paths, sessionName)
			if err != nil {
				return err
			}
			if running {
				return fmt.Errorf("session %q is running; stop it before removing", sessionName)
			}
			if err := session.RemoveSession(paths); err != nil {
				return err
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "session %q removed\n", sessionName)
			return err
		},
	}
}
