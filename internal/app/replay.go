package app

import (
	"fmt"
	"io"
	"os"
	"time"

	"github.com/spf13/cobra"

	"github.com/gurucoyote/remu/internal/session"
	"github.com/gurucoyote/remu/internal/stream"
	"github.com/gurucoyote/remu/internal/termstate"
)

func newReplayCmd() *cobra.Command {
	var (
		timing     bool
		steps      bool
		text       bool
		timestamps bool
	)

	cmd := &cobra.Command{
		Use:   "replay [session]",
		Short: "Replay or dump recorded session output",
		Long: "Without flags replay writes the raw recorded bytes, unchanged.\n\n" +
			"--timing writes the output again with the gaps recorded between chunks.\n" +
			"--steps renders one screen per stretch of geometry, so the wrapping before\n" +
			"and after a resize stays visible.\n\n" +
			"--text prints the recorded output as readable text: escape sequences drop\n" +
			"out, so a coloured program leaves words. --timestamps prefixes each line\n" +
			"with the time its chunk arrived. A text log holds the session content, so\n" +
			"it exists only where --record already wrote the stream.",
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if timing && steps {
				return usageError("--timing and --steps cannot be combined")
			}
			if text && (timing || steps) {
				return usageError("--text cannot be combined with --timing or --steps")
			}
			if timestamps && !text {
				return usageError("--timestamps only makes sense together with --text")
			}
			sessionName, err := resolveSessionArg(args)
			if err != nil {
				return err
			}
			paths, err := session.ResolvePaths(sessionName)
			if err != nil {
				return err
			}

			if text {
				return replayText(cmd, paths, sessionName, timestamps)
			}
			if timing {
				return replayTiming(cmd, paths)
			}
			if steps {
				return replaySteps(cmd, paths, sessionName)
			}

			f, err := os.Open(paths.RecordPath)
			if err != nil {
				if os.IsNotExist(err) {
					return fmt.Errorf("%w: session %q has no recording at %s; it was started without --record, or the folder was removed", session.ErrSessionNotRunning, sessionName, paths.RecordPath)
				}
				return err
			}
			defer f.Close()
			_, err = io.Copy(cmd.OutOrStdout(), f)
			return err
		},
	}

	cmd.Flags().BoolVar(&timing, "timing", false, "replay output with the recorded time gaps")
	cmd.Flags().BoolVar(&steps, "steps", false, "render one screen per recorded geometry")
	cmd.Flags().BoolVar(&text, "text", false, "print the recording as plain text")
	cmd.Flags().BoolVar(&timestamps, "timestamps", false, "prefix each text line with its arrival time")
	return cmd
}

func replayTiming(cmd *cobra.Command, paths session.Paths) error {
	events, err := stream.ReadEventsWithOutput(paths.EventsPath, paths.RecordPath)
	if err != nil {
		return err
	}
	if len(events) == 0 {
		f, err := os.Open(paths.RecordPath)
		if err != nil {
			return err
		}
		defer f.Close()
		_, err = io.Copy(cmd.OutOrStdout(), f)
		return err
	}

	out := cmd.OutOrStdout()
	var last time.Time
	for _, ev := range events {
		if ev.Type != stream.EventOutput || len(ev.Payload) == 0 {
			continue
		}
		if !last.IsZero() {
			if gap := ev.Timestamp.Sub(last); gap > 0 {
				time.Sleep(gap)
			}
		}
		if _, err := out.Write(ev.Payload); err != nil {
			return err
		}
		last = ev.Timestamp
	}
	return nil
}

func replaySteps(cmd *cobra.Command, paths session.Paths, sessionName string) error {
	events, err := stream.ReadEventsWithOutput(paths.EventsPath, paths.RecordPath)
	if err != nil {
		return err
	}
	if len(events) == 0 {
		return fmt.Errorf("session %q has no event recording; only the raw stream exists", sessionName)
	}
	meta, err := session.ReadMetadata(paths.MetaPath)
	if err != nil {
		return err
	}

	out := cmd.OutOrStdout()
	frames := 0
	for _, segment := range termstate.ReconstructSegments(events, meta.Rows, meta.Cols) {
		if segment.Snapshot.Text == "" {
			continue
		}
		frames++
		// Plain text, no escape sequences: this output is for reading, not
		// for re-painting a terminal.
		if _, err := fmt.Fprintf(out, "--- frame %dx%d\n%s\n", segment.Cols, segment.Rows, segment.Snapshot.Text); err != nil {
			return err
		}
	}
	if frames == 0 {
		return fmt.Errorf("session %q has no rendered frames in its event recording", sessionName)
	}
	return nil
}
