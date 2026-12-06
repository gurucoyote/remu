package app

import (
	"context"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/spf13/cobra"

	"github.com/gurucoyote/remu/internal/session"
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
			sessionName := args[0]
			paths, err := session.ResolvePaths(sessionName)
			if err != nil {
				return err
			}
			if state, err := session.QueryStatus(paths, sessionName); err == nil && state.Running {
				return session.AttachInteractive(context.Background(), paths, session.AttachOptions{
					Session:     sessionName,
					ClientID:    chooseClientID(clientID),
					WantControl: !viewer,
					Force:       force,
				})
			}

			meta, err := session.ReadMetadata(paths.MetaPath)
			if err != nil {
				return fmt.Errorf("%w: session %q is not running and no prior session data exists", session.ErrSessionNotRunning, sessionName)
			}

			if _, err := fmt.Fprintf(cmd.ErrOrStderr(), "remu: replaying previous session %q\n", sessionName); err != nil {
				return err
			}
			if err := replaySessionRecord(cmd.OutOrStdout(), paths.RecordPath); err != nil {
				return err
			}

			binary, err := os.Executable()
			if err != nil {
				return err
			}
			rows, cols := startupSize(meta.Rows, meta.Cols)
			startedAt := time.Now()
			if err := session.SpawnDaemon(binary, session.Config{
				Name:     sessionName,
				Command:  meta.Command,
				NoPrompt: meta.NoPrompt,
				Rows:     rows,
				Cols:     cols,
				// Restarting a stopped session honours the same address as start,
				// otherwise the caller waits for a socket the daemon never binds.
				SocketPath: session.SocketOverride(),
			}); err != nil {
				return err
			}
			if err := session.WaitForControlSocket(paths.SocketPath, startedAt, 3*time.Second); err != nil {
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
	return cmd
}

func replaySessionRecord(w io.Writer, path string) error {
	f, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	defer f.Close()
	_, err = io.Copy(w, f)
	return err
}
