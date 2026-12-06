package app

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/gurucoyote/remu/internal/session"
)

func newClearCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "clear [session]",
		Short: "Clear recorded history for a stopped session",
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
			running, err := session.SessionRunning(paths, sessionName)
			if err != nil {
				// Without metadata there is no session to clear; that is exit 3,
				// not a raw file error with exit 1.
				return fmt.Errorf("%w: %v", session.ErrSessionNotRunning, err)
			}
			if running {
				return fmt.Errorf("session %q is running; stop it before clearing history", sessionName)
			}
			if err := session.ClearSessionRecord(paths); err != nil {
				return err
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "session %q history cleared\n", sessionName)
			return err
		},
	}
}
