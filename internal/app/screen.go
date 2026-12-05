package app

import (
	"encoding/json"
	"fmt"
	"os"
	"os/signal"
	"time"

	"github.com/spf13/cobra"

	"github.com/gurucoyote/remu/internal/protocol"
	"github.com/gurucoyote/remu/internal/session"
	"github.com/gurucoyote/remu/internal/termstate"
)

func newScreenCmd() *cobra.Command {
	var asJSON bool
	var watch bool
	var watchInterval time.Duration

	cmd := &cobra.Command{
		Use:   "screen [session]",
		Short: "Show the current rendered screen snapshot",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			sessionName, err := resolveSessionArg(args)
			if err != nil {
				return err
			}
			paths, err := session.ResolvePaths(sessionName)
			if err != nil {
				return err
			}

			if watch {
				return watchScreen(cmd, paths, sessionName, asJSON, watchInterval)
			}

			snapshot, err := loadScreenSnapshot(paths, sessionName)
			if err != nil {
				return err
			}
			if asJSON {
				enc := json.NewEncoder(cmd.OutOrStdout())
				enc.SetIndent("", "  ")
				return enc.Encode(snapshot)
			}
			_, err = fmt.Fprint(cmd.OutOrStdout(), snapshot.Text)
			return err
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "print the snapshot as JSON")
	cmd.Flags().BoolVar(&watch, "watch", false, "watch the screen snapshot for changes")
	cmd.Flags().DurationVar(&watchInterval, "watch-interval", 250*time.Millisecond, "poll interval for --watch")
	return cmd
}

func loadScreenSnapshot(paths session.Paths, sessionName string) (protocol.ScreenSnapshot, error) {
	if state, err := session.QueryStatus(paths, sessionName); err == nil && state.Running {
		return session.QueryScreen(paths, sessionName)
	}

	meta, err := session.ReadMetadata(paths.MetaPath)
	if err != nil {
		return protocol.ScreenSnapshot{}, fmt.Errorf("session %q is not running and no prior session data exists", sessionName)
	}
	snapshot, err := termstate.SnapshotFromEvents(paths.RecordPath, paths.EventsPath, meta.Rows, meta.Cols)
	if err != nil {
		return protocol.ScreenSnapshot{}, err
	}
	return protocol.ScreenSnapshot{
		Rows:      snapshot.Rows,
		Cols:      snapshot.Cols,
		CursorRow: snapshot.CursorRow,
		CursorCol: snapshot.CursorCol,
		Alternate: snapshot.Alternate,
		Text:      snapshot.Text,
		UpdatedAt: snapshot.UpdatedAt,
	}, nil
}

func watchScreen(cmd *cobra.Command, paths session.Paths, sessionName string, asJSON bool, interval time.Duration) error {
	if interval <= 0 {
		interval = 250 * time.Millisecond
	}

	ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt)
	defer stop()

	var last protocol.ScreenSnapshot
	var haveLast bool

	render := func(snapshot protocol.ScreenSnapshot) error {
		if asJSON {
			data, err := json.MarshalIndent(snapshot, "", "  ")
			if err != nil {
				return err
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "%s\n", data)
			return err
		}
		_, err := cmd.OutOrStdout().Write(termstate.RenderForTerminal(termstate.Snapshot{
			Rows:      snapshot.Rows,
			Cols:      snapshot.Cols,
			CursorRow: snapshot.CursorRow,
			CursorCol: snapshot.CursorCol,
			Alternate: snapshot.Alternate,
			Text:      snapshot.Text,
			UpdatedAt: snapshot.UpdatedAt,
		}))
		return err
	}

	for {
		snapshot, err := loadScreenSnapshot(paths, sessionName)
		if err != nil {
			return err
		}
		if !haveLast || !sameSnapshot(last, snapshot) {
			if err := render(snapshot); err != nil {
				return err
			}
			last = snapshot
			haveLast = true
		}

		state, err := session.QueryStatus(paths, sessionName)
		if err != nil || !state.Running {
			return nil
		}

		select {
		case <-ctx.Done():
			return nil
		case <-time.After(interval):
		}
	}
}

func sameSnapshot(a, b protocol.ScreenSnapshot) bool {
	return a.Rows == b.Rows &&
		a.Cols == b.Cols &&
		a.CursorRow == b.CursorRow &&
		a.CursorCol == b.CursorCol &&
		a.Alternate == b.Alternate &&
		a.Text == b.Text
}
