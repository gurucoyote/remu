package app

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/gurucoyote/remu/internal/session"
)

// snapshotFile is the part of a saved `screen --json` document that diff uses.
type snapshotFile struct {
	Text string `json:"text"`
}

func newDiffCmd() *cobra.Command {
	var asJSON bool

	cmd := &cobra.Command{
		Use:   "diff <session> <snapshot.json>",
		Short: "Compare the screen with a saved snapshot",
		Long: "Compares the current screen of a session with a snapshot written by\n" +
			"`remu screen --json`. Prints only the lines that differ: '-' for a line\n" +
			"that is gone, '+' for a line that is new.\n\n" +
			"Exit codes: 0 identical, 1 different, 3 session missing, 2 unreadable\n" +
			"snapshot or bad invocation.",
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			sessionName := args[0]
			paths, err := session.ResolvePaths(sessionName)
			if err != nil {
				return err
			}

			oldScreen, err := readSnapshotFile(args[1])
			if err != nil {
				return usageError("%v", err)
			}
			current, err := loadScreenSnapshot(paths, sessionName)
			if err != nil {
				return err
			}

			changes := diffLines(oldScreen.Text, current.Text)
			if asJSON {
				payload := struct {
					Version int          `json:"version"`
					Session string       `json:"session"`
					Equal   bool         `json:"equal"`
					Changes []LineChange `json:"changes"`
				}{
					Version: 1,
					Session: sessionName,
					Equal:   len(changes) == 0,
					Changes: changes,
				}
				if payload.Changes == nil {
					payload.Changes = []LineChange{}
				}
				enc := json.NewEncoder(cmd.OutOrStdout())
				enc.SetIndent("", "  ")
				if err := enc.Encode(payload); err != nil {
					return err
				}
			} else if len(changes) == 0 {
				if _, err := fmt.Fprintln(cmd.OutOrStdout(), "no differences"); err != nil {
					return err
				}
			} else {
				if err := writeChanges(cmd.OutOrStdout(), changes); err != nil {
					return err
				}
			}

			if len(changes) > 0 {
				// Same convention as diff(1): a difference is the answer, not an
				// error to explain.
				return &ExitError{Code: 1}
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "print the changes as JSON")
	return cmd
}

func readSnapshotFile(path string) (snapshotFile, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return snapshotFile{}, err
	}
	var snapshot snapshotFile
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return snapshotFile{}, fmt.Errorf("snapshot %s is not screen JSON: %w", path, err)
	}
	return snapshot, nil
}

// writeChanges prints one line per change, prefixed so a reader hears what is
// old and what is new.
func writeChanges(out io.Writer, changes []LineChange) error {
	for _, change := range changes {
		switch {
		case change.Old != "" && change.New != "":
			if _, err := fmt.Fprintf(out, "%d: -%s\n+%s\n", change.Line, change.Old, change.New); err != nil {
				return err
			}
		case change.Old != "":
			if _, err := fmt.Fprintf(out, "%d: -%s\n", change.Line, change.Old); err != nil {
				return err
			}
		default:
			if _, err := fmt.Fprintf(out, "%d: +%s\n", change.Line, change.New); err != nil {
				return err
			}
		}
	}
	return nil
}

// lineNumbers lists the changed rows once each, for short summaries.
func lineNumbers(changes []LineChange) string {
	seen := make(map[int]bool, len(changes))
	out := make([]string, 0, len(changes))
	for _, change := range changes {
		if seen[change.Line] {
			continue
		}
		seen[change.Line] = true
		out = append(out, strconv.Itoa(change.Line))
	}
	return strings.Join(out, ", ")
}
