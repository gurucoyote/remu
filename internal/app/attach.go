package app

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/gurucoyote/remu/internal/session"
)

func newAttachCmd() *cobra.Command {
	var force bool
	var viewer bool
	var clientID string
	var classicKeys bool
	var restart bool

	cmd := &cobra.Command{
		Use:   "attach <session>",
		Short: "Attach to an existing session",
		Long: "Attaches to a running session. A stopped session is not restarted by\n" +
			"accident: attach shows its last recorded screen and stops with the\n" +
			"child's exit code, because starting something new is a request, not a\n" +
			"side effect. --restart asks for that start explicitly and keeps what\n" +
			"attach did before: replay, then run the same command again.",
		Args: requireSessionArg,
		RunE: func(cmd *cobra.Command, args []string) error {
			sessionName := args[0]
			prefix, err := attachPrefix()
			if err != nil {
				return err
			}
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
					Prefix:      prefix,
					ClassicKeys: classicKeys,
				})
			}

			meta, err := session.ReadMetadata(paths.MetaPath)
			if err != nil {
				return fmt.Errorf("%w: session %q is not running and no prior session data exists", session.ErrSessionNotRunning, sessionName)
			}

			if !restart {
				return refuseStoppedSession(cmd, paths, sessionName, meta)
			}

			// A session started without --record has no stream to replay; that
			// is not an error, it just starts again without a prologue.
			_, statErr := os.Stat(paths.RecordPath)
			hasRecord := statErr == nil
			if statErr != nil && !os.IsNotExist(statErr) {
				return statErr
			}
			if hasRecord {
				if _, err := fmt.Fprintf(cmd.ErrOrStderr(), "remu: replaying previous session %q\n", sessionName); err != nil {
					return err
				}
				if err := replaySessionRecord(cmd.OutOrStdout(), paths.RecordPath); err != nil {
					return err
				}
			} else {
				if _, err := fmt.Fprintf(cmd.ErrOrStderr(), "remu: session %q has no recording; starting it again without a replay\n", sessionName); err != nil {
					return err
				}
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
				// A session that was recorded keeps recording; one that was not
				// stays silent, so attach cannot turn a private session into a
				// transcript by accident.
				Record: hasRecord,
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
				Prefix:      prefix,
				ClassicKeys: classicKeys,
			})
		},
	}
	cmd.Flags().BoolVar(&force, "force", false, "steal control if another controller is present")
	cmd.Flags().BoolVar(&viewer, "viewer", false, "attach as viewer")
	cmd.Flags().StringVar(&clientID, "client-id", "", "explicit client id")
	cmd.Flags().BoolVar(&classicKeys, "classic-keys", false, "also read Ctrl-\\ detach, Ctrl-] take control, Ctrl-/ release")
	cmd.Flags().BoolVar(&restart, "restart", false, "start a stopped session again instead of refusing")
	return cmd
}

// refuseStoppedSession shows what the stopped session left behind and stops
// with the child's exit status. It never starts anything: a session that ended
// is a fact, and a restart is a decision the caller has to make.
func refuseStoppedSession(cmd *cobra.Command, paths session.Paths, name string, meta session.Metadata) error {
	shown := false
	if text, err := screenText(paths, name); err == nil {
		if _, err := io.WriteString(cmd.OutOrStdout(), text); err != nil {
			return err
		}
		shown = strings.TrimSpace(text) != ""
	}

	state := "is not running"
	if meta.ExitCode != nil {
		state = fmt.Sprintf("is not running (the child exited with %d)", *meta.ExitCode)
	}
	if shown {
		return fmt.Errorf("%w: session %q %s; the screen above is its last recorded screen; run `remu attach --restart %s` to start it again", session.ErrSessionNotRunning, name, state, name)
	}
	return fmt.Errorf("%w: session %q %s and it has no recording to show; run `remu attach --restart %s` to start it again", session.ErrSessionNotRunning, name, state, name)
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
