package app

import (
	"fmt"
	"io"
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
			return startDetached(cmd.OutOrStdout(), args[0], session.Config{
				Command:  childCommand(args[1:]),
				NoPrompt: noPrompt,
				Rows:     rows,
				Cols:     cols,
				Hold:     hold,
				// An explicit --record-max is a request to record; --record is
				// the plain way to say it. Without either, nothing is written.
				RecordMaxBytes: recordMax,
				Record:         record || cmd.Flags().Changed("record-max"),
			})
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

// startDetached is the shared body of start, `tmux new-session` and
// `screen -dmS`: it starts the daemon, waits until its socket answers, and
// reports the name in out (io.Discard for the compatibility spellings, which
// stay silent like their originals).
func startDetached(out io.Writer, name string, cfg session.Config) error {
	history, err := historyLines()
	if err != nil {
		return err
	}
	paths, err := session.ResolvePaths(name)
	if err != nil {
		return err
	}
	if running, err := session.SessionRunning(paths, name); err == nil && running {
		return sessionExistsError(name)
	}
	binary, err := os.Executable()
	if err != nil {
		return err
	}
	cfg.Name = name
	cfg.HistoryLines = history
	cfg.SocketPath = session.SocketOverride()
	startedAt := time.Now()
	if err := session.SpawnDaemon(binary, cfg); err != nil {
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
	_, err = fmt.Fprintf(out, "started session %q\n", name)
	return err
}
