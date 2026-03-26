package app

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/esar/tools/go/ptyshare/internal/session"
)

func newDetachCmd() *cobra.Command {
	var clientID string

	cmd := &cobra.Command{
		Use:   "detach [session]",
		Short: "Detach an attached client from a session",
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

			id, err := resolveDetachTarget(state, clientID)
			if err != nil {
				return err
			}
			if err := session.SendDetach(paths, sessionName, id); err != nil {
				return err
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "session %q detached %s\n", sessionName, id)
			return err
		},
	}

	cmd.Flags().StringVar(&clientID, "client-id", "", "attached client id to detach when inference is ambiguous")
	return cmd
}
