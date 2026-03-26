package app

import (
	"context"

	"github.com/spf13/cobra"

	"github.com/esar/tools/go/ptyshare/internal/session"
)

func newAttachCmd() *cobra.Command {
	var force bool
	var viewer bool
	var clientID string

	cmd := &cobra.Command{
		Use:   "attach <session>",
		Short: "Attach to an existing session",
		Args:  requireSessionArg,
		RunE: func(cmd *cobra.Command, args []string) error {
			paths, err := session.ResolvePaths(args[0])
			if err != nil {
				return err
			}
			return session.AttachInteractive(context.Background(), paths, session.AttachOptions{
				Session:     args[0],
				ClientID:    chooseClientID(clientID),
				WantControl: !viewer,
				Force:       force,
			})
		},
	}
	cmd.Flags().BoolVar(&force, "force", false, "steal control if another controller is present")
	cmd.Flags().BoolVar(&viewer, "viewer", false, "attach as viewer")
	cmd.Flags().StringVar(&clientID, "client-id", "", "explicit client id")
	return cmd
}
