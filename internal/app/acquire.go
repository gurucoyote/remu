package app

import (
	"github.com/spf13/cobra"

	"github.com/esar/tools/go/ptyshare/internal/session"
)

func newAcquireCmd() *cobra.Command {
	var force bool
	var clientID string

	cmd := &cobra.Command{
		Use:    "acquire [session]",
		Short:  "Acquire control of a session",
		Hidden: true,
		Args:   cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			sessionName, err := resolveSessionArg(args)
			if err != nil {
				return err
			}
			id, err := explicitClientID(clientID)
			if err != nil {
				return err
			}
			paths, err := session.ResolvePaths(sessionName)
			if err != nil {
				return err
			}
			return session.SendAcquire(paths, sessionName, id, force)
		},
	}

	cmd.Flags().BoolVar(&force, "force", false, "steal control from the current controller")
	cmd.Flags().StringVar(&clientID, "client-id", "", "attached client id to promote")
	return cmd
}
