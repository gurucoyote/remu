package app

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/gurucoyote/remu/internal/session"
)

func newRemoveCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "rm [session]",
		Short: "Remove a stopped session completely",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			sessionArg, err := resolveSessionArg(args)
			if err != nil {
				return err
			}
			targets, err := expandSessionPattern(sessionArg)
			if err != nil {
				return err
			}
			var failures []string
			for _, sessionName := range targets {
				if err := removeOneSession(cmd, sessionName); err != nil {
					failures = append(failures, err.Error())
				}
			}
			if len(failures) > 0 {
				return fmt.Errorf("%s", strings.Join(failures, "; "))
			}
			return nil
		},
	}
}

func removeOneSession(cmd *cobra.Command, sessionName string) error {
	paths, err := session.ResolvePaths(sessionName)
	if err != nil {
		return err
	}
	running, err := session.SessionRunning(paths, sessionName)
	if err != nil {
		return fmt.Errorf("%w: %s has no session folder at %s; rm must run where the session lives", session.ErrSessionNotRunning, sessionName, paths.SessionDir)
	}
	if running {
		return fmt.Errorf("session %q is running; stop it before removing", sessionName)
	}
	if err := session.RemoveSession(paths); err != nil {
		return err
	}
	_, err = fmt.Fprintf(cmd.OutOrStdout(), "session %q removed\n", sessionName)
	return err
}
