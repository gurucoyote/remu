package app

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/esar/tools/go/ptyshare/internal/session"
)

func newControlCmd() *cobra.Command {
	var clientID string

	cmd := &cobra.Command{
		Use:   "control [session]",
		Short: "Take control of a session",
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

			targetID, err := resolveControlTarget(state, clientID)
			if err != nil {
				return err
			}
			if targetID == state.ControllerClientID {
				_, err := fmt.Fprintf(cmd.OutOrStdout(), "session %q already controlled by %s\n", sessionName, targetID)
				return err
			}

			if err := session.SendAcquire(paths, sessionName, targetID, true); err != nil {
				return err
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "session %q control -> %s\n", sessionName, targetID)
			return err
		},
	}

	cmd.Flags().StringVar(&clientID, "client-id", "", "attached client id to promote when inference is ambiguous")
	return cmd
}
