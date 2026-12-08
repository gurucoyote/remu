package app

import (
	"fmt"
	"os"
	"time"

	"github.com/spf13/cobra"

	"github.com/gurucoyote/remu/internal/session"
)

func newStartCmd() *cobra.Command {
	var noPrompt bool
	var hold bool
	var record bool
	var recordMax int64

	cmd := &cobra.Command{
		Use:   "start <session> [cmd...]",
		Short: "Create a detached session",
		Long: "Starts a detached session. Without --hold the session ends when the child\n" +
			"exits; with --hold the daemon keeps the last screen, the exit code and the\n" +
			"recording readable until `remu kill` stops it.",
		Args: requireSessionArg,
		RunE: func(cmd *cobra.Command, args []string) error {
			rows, cols := startupSize(0, 0)
			history, err := historyLines()
			if err != nil {
				return err
			}
			paths, err := session.ResolvePaths(args[0])
			if err != nil {
				return err
			}
			running, err := session.SessionRunning(paths, args[0])
			if err == nil && running {
				return sessionExistsError(args[0])
			}
			binary, err := os.Executable()
			if err != nil {
				return err
			}
			startedAt := time.Now()
			if err := session.SpawnDaemon(binary, session.Config{
				Name:           args[0],
				Command:        childCommand(args[1:]),
				NoPrompt:       noPrompt,
				Rows:           rows,
				Cols:           cols,
				Hold:           hold,
				SocketPath:     session.SocketOverride(),
				RecordMaxBytes: recordMax,
				HistoryLines:   history,
				// An explicit --record-max is a request to record; --record is
				// the plain way to say it. Without either, nothing is written.
				Record: record || cmd.Flags().Changed("record-max"),
			}); err != nil {
				return err
			}
			if err := session.WaitForControlSocket(paths.SocketPath, startedAt, 3*time.Second); err != nil {
				// A daemon that dies while listening (a socket path over the
				// ~107 byte limit, for instance) leaves only its log behind.
				if tail := session.DaemonLogTail(paths); tail != "" {
					return fmt.Errorf("%w: %s", err, tail)
				}
				return err
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "started session %q\n", args[0])
			return err
		},
	}

	cmd.Flags().BoolVar(&noPrompt, "no-prompt", false, "disable automatic prompt marker injection")
	cmd.Flags().BoolVar(&hold, "hold", false, "keep the session after the child exits")
	cmd.Flags().BoolVar(&record, "record", false, "record the terminal stream to disk (opt-in; the stream holds everything typed)")
	cmd.Flags().Int64Var(&recordMax, "record-max", defaultRecordMax, "with --record: stop after this many bytes (0 records everything)")
	// Everything after the session name belongs to the child command, so
	// remu start demo bash -lc 'echo hi' passes -lc through instead of
	// letting cobra reject it as an unknown flag.
	cmd.Flags().SetInterspersed(false)
	return cmd
}
