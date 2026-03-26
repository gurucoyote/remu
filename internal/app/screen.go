package app

import (
	"encoding/json"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/esar/tools/go/ptyshare/internal/protocol"
	"github.com/esar/tools/go/ptyshare/internal/session"
	"github.com/esar/tools/go/ptyshare/internal/termstate"
)

func newScreenCmd() *cobra.Command {
	var asJSON bool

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
	snapshot, err := termstate.SnapshotRecord(paths.RecordPath, meta.Rows, meta.Cols)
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
