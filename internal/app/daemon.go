package app

import (
	"github.com/spf13/cobra"

	"github.com/gurucoyote/remu/internal/session"
)

func newDaemonCmd() *cobra.Command {
	var noPrompt bool
	var hold bool
	var record bool
	var recordMax int64
	var rows int
	var cols int
	var history int

	cmd := &cobra.Command{
		Use:    "daemon <session> [cmd...]",
		Short:  "Run the hidden session daemon",
		Hidden: true,
		Args:   requireSessionArg,
		RunE: func(cmd *cobra.Command, args []string) error {
			return session.RunDaemon(session.Config{
				Name:           args[0],
				Command:        args[1:],
				NoPrompt:       noPrompt,
				Rows:           rows,
				Cols:           cols,
				Hold:           hold,
				SocketPath:     session.SocketOverride(),
				RecordMaxBytes: recordMax,
				Record:         record,
				HistoryLines:   history,
			})
		},
	}
	cmd.Flags().BoolVar(&noPrompt, "no-prompt", false, "disable automatic prompt marker injection")
	cmd.Flags().BoolVar(&hold, "hold", false, "keep the daemon alive after the child exits")
	cmd.Flags().IntVar(&rows, "rows", 0, "initial terminal rows")
	cmd.Flags().IntVar(&cols, "cols", 0, "initial terminal cols")
	cmd.Flags().BoolVar(&record, "record", false, "record the terminal stream to disk")
	cmd.Flags().Int64Var(&recordMax, "record-max", defaultRecordMax, "with --record: stop after this many bytes (0 records everything)")
	cmd.Flags().IntVar(&history, "history", 0, "lines of scrollback the screen model keeps (0 keeps none)")
	return cmd
}
