package app

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/spf13/cobra"

	"github.com/gurucoyote/remu/internal/session"
)

func newNewCmd() *cobra.Command {
	var force bool
	var viewer bool
	var clientID string
	var noPrompt bool
	var record bool
	var recordMax int64
	var classicKeys bool

	cmd := &cobra.Command{
		Use:   "new <session> [cmd...]",
		Short: "Create a session and attach",
		Args:  requireSessionArg,
		RunE: func(cmd *cobra.Command, args []string) error {
			sessionName := args[0]
			command := childCommand(args[1:])
			rows, cols := startupSize(0, 0)
			history, err := historyLines()
			if err != nil {
				return err
			}
			prefix, err := attachPrefix()
			if err != nil {
				return err
			}
			paths, err := session.ResolvePaths(sessionName)
			if err != nil {
				return err
			}
			if running, err := session.SessionRunning(paths, sessionName); err == nil && running {
				return sessionExistsError(sessionName)
			}
			binary, err := os.Executable()
			if err != nil {
				return err
			}
			startedAt := time.Now()
			if err := session.SpawnDaemon(binary, session.Config{
				Name:           sessionName,
				Command:        command,
				NoPrompt:       noPrompt,
				Rows:           rows,
				Cols:           cols,
				RecordMaxBytes: recordMax,
				HistoryLines:   history,
				Record:         record || cmd.Flags().Changed("record-max"),
				SocketPath:     session.SocketOverride(),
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
	cmd.Flags().BoolVar(&record, "record", false, "record the terminal stream to disk (opt-in; the stream holds everything typed)")
	cmd.Flags().Int64Var(&recordMax, "record-max", defaultRecordMax, "with --record: stop after this many bytes (0 records everything)")
	cmd.Flags().BoolVar(&noPrompt, "no-prompt", false, "disable automatic prompt marker injection")
	cmd.Flags().BoolVar(&classicKeys, "classic-keys", false, "also read Ctrl-\\ detach, Ctrl-] take control, Ctrl-/ release")
	cmd.Flags().SetInterspersed(false)
	return cmd
}

func sessionExistsError(sessionName string) error {
	return fmt.Errorf("session %q already exists and is running; use attach or kill", sessionName)
}
