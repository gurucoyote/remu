package app

import (
	"encoding/json"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/gurucoyote/remu/internal/protocol"
	"github.com/gurucoyote/remu/internal/session"
	"github.com/gurucoyote/remu/internal/termstate"
)

func newScreenCmd() *cobra.Command {
	var asJSON bool
	var asAttrs bool
	var watch bool
	var watchInterval time.Duration
	var history int
	var fromLine int

	cmd := &cobra.Command{
		Use:   "screen [session]",
		Short: "Show the current rendered screen snapshot",
		Long: "Plain output is the screen text, unchanged.\n\n" +
			"--history N prints up to N lines that scrolled off the top above the\n" +
			"screen, oldest first, followed by the screen itself; --from-line M starts\n" +
			"at retained line M instead (1 is the oldest line the session still has).\n" +
			"REMU_HISTORY sets how many lines a session keeps (default 1000, 0 keeps\n" +
			"none).\n\n" +
			"--json prints the versioned schema from planning/screen-json-v1.md:\n" +
			"size, cursor, alternate flag, text and spans with fg, bg, bold, reverse\n" +
			"and underline.\n" +
			"--attrs prints the same information as one line per screen row with the\n" +
			"attributes in brackets in front of each run.",
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if asJSON && asAttrs {
				return usageError("--json and --attrs cannot be combined")
			}
			if history < 0 {
				return usageError("--history needs a non-negative line count")
			}
			if fromLine < 1 && cmd.Flags().Changed("from-line") {
				return usageError("--from-line needs a line number of 1 or more")
			}
			if history > 0 && fromLine > 0 {
				return usageError("--history and --from-line cannot be combined")
			}
			if (history > 0 || fromLine > 0) && (asJSON || asAttrs) {
				return usageError("--history and --from-line print plain text and cannot be combined with --json or --attrs")
			}
			if (history > 0 || fromLine > 0) && watch {
				return usageError("--history and --from-line cannot be combined with --watch")
			}
			sessionName, err := resolveSessionArg(args)
			if err != nil {
				return err
			}
			paths, err := session.ResolvePaths(sessionName)
			if err != nil {
				return err
			}

			if watch {
				return watchScreen(cmd, paths, sessionName, asJSON, asAttrs, watchInterval)
			}

			if asJSON || asAttrs {
				screen, err := loadStyledScreen(paths, sessionName)
				if err != nil {
					return err
				}
				if asJSON {
					enc := json.NewEncoder(cmd.OutOrStdout())
					enc.SetIndent("", "  ")
					return enc.Encode(screen)
				}
				_, err = fmt.Fprint(cmd.OutOrStdout(), formatStyledScreen(screen))
				return err
			}

			wanted := history
			ring, err := historyLines()
			if err != nil {
				return err
			}
			if fromLine > 0 {
				// The absolute line needs everything the session kept; the
				// answer is trimmed to the requested start below.
				wanted = ring
			}
			snapshot, historyText, err := loadScreenWithHistory(paths, sessionName, wanted)
			if err != nil {
				return err
			}
			if history == 0 && fromLine == 0 {
				_, err = fmt.Fprint(cmd.OutOrStdout(), snapshot.Text)
				return err
			}
			_, err = fmt.Fprint(cmd.OutOrStdout(), renderScreenRange(snapshot, historyText, fromLine))
			return err
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "print the screen as versioned JSON with spans")
	cmd.Flags().BoolVar(&asAttrs, "attrs", false, "print one line per row with attribute runs")
	cmd.Flags().BoolVar(&watch, "watch", false, "watch the screen snapshot for changes")
	cmd.Flags().DurationVar(&watchInterval, "watch-interval", 250*time.Millisecond, "poll interval for --watch")
	cmd.Flags().IntVar(&history, "history", 0, "lines above the screen to include (scrolled-off text)")
	cmd.Flags().IntVar(&fromLine, "from-line", 0, "start at retained line M, oldest line is 1")
	return cmd
}

// renderScreenRange joins the scrolled-off lines and the screen into one text,
// optionally starting at retained line fromLine (1-based).
func renderScreenRange(snapshot protocol.ScreenSnapshot, historyText []string, fromLine int) string {
	lines := make([]string, 0, len(historyText)+snapshot.Rows)
	lines = append(lines, historyText...)
	if snapshot.Text != "" {
		lines = append(lines, strings.Split(snapshot.Text, "\n")...)
	}
	if fromLine > 0 {
		if fromLine > len(lines) {
			return ""
		}
		lines = lines[fromLine-1:]
	}
	return strings.Join(lines, "\n")
}

// requireRecording explains a stopped session without a stream, instead of
// letting the missing file surface as a raw file error.
func requireRecording(paths session.Paths, sessionName string) error {
	if _, err := os.Stat(paths.RecordPath); err == nil {
		return nil
	} else if !os.IsNotExist(err) {
		return err
	}
	return fmt.Errorf("%w: session %q was not recorded, so a stopped session has no screen to rebuild; start it with --record to keep one", session.ErrSessionNotRunning, sessionName)
}

func loadScreenSnapshot(paths session.Paths, sessionName string) (protocol.ScreenSnapshot, error) {
	if state, err := session.QueryStatus(paths, sessionName); err == nil && state.Running {
		return session.QueryScreen(paths, sessionName)
	}

	meta, err := session.ReadMetadata(paths.MetaPath)
	if err != nil {
		return protocol.ScreenSnapshot{}, fmt.Errorf("%w: %s (no metadata at %s, socket %s)", session.ErrSessionNotRunning, sessionName, paths.MetaPath, paths.SocketPath)
	}
	if err := requireRecording(paths, sessionName); err != nil {
		return protocol.ScreenSnapshot{}, err
	}
	ring, err := historyLines()
	if err != nil {
		return protocol.ScreenSnapshot{}, err
	}
	snapshot, err := termstate.SnapshotFromEventsWithHistory(paths.RecordPath, paths.EventsPath, meta.Rows, meta.Cols, ring)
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

// loadScreenWithHistory is the screen plus scrolled-off lines above it, from a
// running session or from the recording of a stopped one. A count of zero asks
// for the screen alone.
func loadScreenWithHistory(paths session.Paths, sessionName string, count int) (protocol.ScreenSnapshot, []string, error) {
	if count <= 0 {
		snapshot, err := loadScreenSnapshot(paths, sessionName)
		return snapshot, nil, err
	}
	if state, err := session.QueryStatus(paths, sessionName); err == nil && state.Running {
		return session.QueryScreenWithHistory(paths, sessionName, count)
	}

	meta, err := session.ReadMetadata(paths.MetaPath)
	if err != nil {
		return protocol.ScreenSnapshot{}, nil, fmt.Errorf("%w: %s (no metadata at %s, socket %s)", session.ErrSessionNotRunning, sessionName, paths.MetaPath, paths.SocketPath)
	}
	if err := requireRecording(paths, sessionName); err != nil {
		return protocol.ScreenSnapshot{}, nil, err
	}
	ring, err := historyLines()
	if err != nil {
		return protocol.ScreenSnapshot{}, nil, err
	}
	snapshot, err := termstate.SnapshotFromEventsWithHistory(paths.RecordPath, paths.EventsPath, meta.Rows, meta.Cols, ring)
	if err != nil {
		return protocol.ScreenSnapshot{}, nil, err
	}
	historyText, err := termstate.HistoryFromEvents(paths.RecordPath, paths.EventsPath, meta.Rows, meta.Cols, ring, count)
	if err != nil {
		return protocol.ScreenSnapshot{}, nil, err
	}
	return protocol.ScreenSnapshot{
		Rows:      snapshot.Rows,
		Cols:      snapshot.Cols,
		CursorRow: snapshot.CursorRow,
		CursorCol: snapshot.CursorCol,
		Alternate: snapshot.Alternate,
		Text:      snapshot.Text,
		UpdatedAt: snapshot.UpdatedAt,
	}, historyText, nil
}

// loadStyledScreen is the same screen, with the attribute spans of the schema.
func loadStyledScreen(paths session.Paths, sessionName string) (protocol.StyledScreen, error) {
	if state, err := session.QueryStatus(paths, sessionName); err == nil && state.Running {
		return session.QueryStyled(paths, sessionName)
	}

	meta, err := session.ReadMetadata(paths.MetaPath)
	if err != nil {
		return protocol.StyledScreen{}, fmt.Errorf("%w: %s (no metadata at %s, socket %s)", session.ErrSessionNotRunning, sessionName, paths.MetaPath, paths.SocketPath)
	}
	if err := requireRecording(paths, sessionName); err != nil {
		return protocol.StyledScreen{}, err
	}
	styled, err := termstate.StyledFromEvents(paths.RecordPath, paths.EventsPath, meta.Rows, meta.Cols)
	if err != nil {
		return protocol.StyledScreen{}, err
	}
	return protocol.StyledScreen{
		Version:   styled.Version,
		Rows:      styled.Rows,
		Cols:      styled.Cols,
		CursorRow: styled.CursorRow,
		CursorCol: styled.CursorCol,
		Alternate: styled.Alternate,
		Text:      styled.Text,
		Spans:     toProtocolSpans(styled.Spans),
		UpdatedAt: styled.UpdatedAt,
	}, nil
}

func toProtocolSpans(spans []termstate.Span) []protocol.StyledSpan {
	out := make([]protocol.StyledSpan, 0, len(spans))
	for _, span := range spans {
		out = append(out, protocol.StyledSpan{
			Row:           span.Row,
			Col:           span.Col,
			Text:          span.Text,
			Fg:            span.Fg,
			Bg:            span.Bg,
			Bold:          span.Bold,
			Dim:           span.Dim,
			Italic:        span.Italic,
			Reverse:       span.Reverse,
			Strikethrough: span.Strikethrough,
			Underline:     span.Underline,
			Link:          span.Link,
		})
	}
	return out
}

func watchScreen(cmd *cobra.Command, paths session.Paths, sessionName string, asJSON, asAttrs bool, interval time.Duration) error {
	if interval <= 0 {
		interval = 250 * time.Millisecond
	}

	ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt)
	defer stop()

	var last protocol.ScreenSnapshot
	var lastStyled protocol.StyledScreen
	var haveLast bool

	render := func(snapshot protocol.ScreenSnapshot) error {
		if asJSON || asAttrs {
			screen, err := loadStyledScreen(paths, sessionName)
			if err != nil {
				return err
			}
			if asJSON {
				data, err := json.MarshalIndent(screen, "", "  ")
				if err != nil {
					return err
				}
				_, err = fmt.Fprintf(cmd.OutOrStdout(), "%s\n", data)
				return err
			}
			_, err = fmt.Fprint(cmd.OutOrStdout(), formatStyledScreen(screen))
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
		changed := !haveLast || !sameSnapshot(last, snapshot)
		if changed && (asJSON || asAttrs) {
			// The spans decide what changed visually, the text alone does not.
			if screen, err := loadStyledScreen(paths, sessionName); err == nil {
				changed = !sameStyledScreen(lastStyled, screen)
				lastStyled = screen
			}
		}
		if changed {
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

func sameStyledScreen(a, b protocol.StyledScreen) bool {
	if a.Rows != b.Rows || a.Cols != b.Cols || a.CursorRow != b.CursorRow ||
		a.CursorCol != b.CursorCol || a.Alternate != b.Alternate || a.Text != b.Text {
		return false
	}
	if len(a.Spans) != len(b.Spans) {
		return false
	}
	for i := range a.Spans {
		if a.Spans[i] != b.Spans[i] {
			return false
		}
	}
	return true
}
