package app

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/spf13/cobra"

	"github.com/esar/tools/go/ptyshare/internal/session"
)

func newNewCmd() *cobra.Command {
	var force bool
	var viewer bool
	var clientID string
	var noPrompt bool

	cmd := &cobra.Command{
		Use:   "new <session> [cmd...]",
		Short: "Create a session and attach",
		Args:  requireSessionArg,
		RunE: func(cmd *cobra.Command, args []string) error {
			sessionName := args[0]
			command := args[1:]
			paths, err := session.ResolvePaths(sessionName)
			if err != nil {
				return err
			}
			if state, err := session.QueryStatus(paths, sessionName); err == nil && state.Running {
				return sessionExistsError(sessionName)
			}
			if meta, err := session.ReadMetadata(paths.MetaPath); err == nil && meta.Running {
				return sessionExistsError(sessionName)
			}
			binary, err := os.Executable()
			if err != nil {
				return err
			}
			if err := session.SpawnDaemon(binary, session.Config{
				Name:     sessionName,
				Command:  command,
				NoPrompt: noPrompt,
			}); err != nil {
				return err
			}
			if err := session.WaitForControlSocket(paths.SocketPath, 3*time.Second); err != nil {
				return err
			}
			return session.AttachInteractive(context.Background(), paths, session.AttachOptions{
				Session:     sessionName,
				ClientID:    chooseClientID(clientID),
				WantControl: !viewer,
				Force:       force,
			})
		},
	}

	cmd.Flags().BoolVar(&force, "force", false, "steal control if another controller is present")
	cmd.Flags().BoolVar(&viewer, "viewer", false, "attach as viewer")
	cmd.Flags().StringVar(&clientID, "client-id", "", "explicit client id")
	cmd.Flags().BoolVar(&noPrompt, "no-prompt", false, "disable automatic prompt marker injection")
	return cmd
}

func sessionExistsError(sessionName string) error {
	return fmt.Errorf("session %q already exists and is running; use attach or kill", sessionName)
}
