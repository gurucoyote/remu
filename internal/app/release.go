package app

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/esar/tools/go/ptyshare/internal/session"
)

func newReleaseCmd() *cobra.Command {
	var clientID string

	cmd := &cobra.Command{
		Use:   "release [session]",
		Short: "Release control of a session",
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
				return err
			}

			id, err := resolveReleaseTarget(state, clientID)
			if err != nil {
				return err
			}
			if id == "" {
				_, err := fmt.Fprintf(cmd.OutOrStdout(), "session %q already has no controller\n", sessionName)
				return err
			}

			if err := session.SendRelease(paths, sessionName, id); err != nil {
				return err
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "session %q released from %s\n", sessionName, id)
			return err
		},
	}
	cmd.Flags().StringVar(&clientID, "client-id", "", "attached client id to release when overriding automatic selection")
	return cmd
}
