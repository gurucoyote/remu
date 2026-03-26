package app

import (
	"github.com/spf13/cobra"

	"github.com/esar/tools/go/ptyshare/internal/session"
)

func newAcquireCmd() *cobra.Command {
	var force bool
	var clientID string

	cmd := &cobra.Command{
		Use:   "acquire <session>",
		Short: "Acquire control of a session",
		Hidden: true,
		Args:  requireSessionArg,
		RunE: func(cmd *cobra.Command, args []string) error {
			id, err := explicitClientID(clientID)
			if err != nil {
				return err
			}
			paths, err := session.ResolvePaths(args[0])
			if err != nil {
				return err
			}
			return session.SendAcquire(paths, args[0], id, force)
		},
	}

	cmd.Flags().BoolVar(&force, "force", false, "steal control from the current controller")
	cmd.Flags().StringVar(&clientID, "client-id", "", "attached client id to promote")
	return cmd
}
