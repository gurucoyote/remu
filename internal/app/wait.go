package app

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/spf13/cobra"

	"github.com/gurucoyote/remu/internal/protocol"
	"github.com/gurucoyote/remu/internal/session"
)

type waitCondition struct {
	kind          string
	text          string
	idle          time.Duration
	caseSensitive bool
}

type waitResult struct {
	Condition string       `json:"condition"`
	Matched   string       `json:"matched,omitempty"`
	Line      int          `json:"line,omitempty"`
	Column    int          `json:"column,omitempty"`
	IdleMS    int64        `json:"idle_ms,omitempty"`
	ExitCode  *int         `json:"exit_code,omitempty"`
	Changes   []LineChange `json:"changes,omitempty"`
	At        time.Time    `json:"at"`
}

func newWaitCmd() *cobra.Command {
	var (
		text          string
		idle          time.Duration
		waitExit      bool
		changed       bool
		timeout       time.Duration
		interval      time.Duration
		asJSON        bool
		caseSensitive bool
	)

	cmd := &cobra.Command{
		Use:   "wait <session>",
		Short: "Wait until the screen shows text, changes, goes idle, or the child exits",
		Long: "Wait on the sidecar state of a session instead of sleeping and polling.\n\n" +
			"--text waits until the text appears on the rendered screen, --changed until\n" +
			"the screen differs from the state at the start of the wait, --idle until no\n" +
			"output arrived for the given duration, --exit until the child exited (then\n" +
			"wait returns the child's exit code). Exactly one condition is allowed.\n\n" +
			"Exit codes: 0 condition met, 4 timeout, 3 session missing or stopped,\n" +
			"2 bad invocation. With --exit the child's exit code is returned instead.",
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) > 1 {
				return usageError("expected at most one session name, got %d arguments", len(args))
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			textSet := cmd.Flags().Changed("text")
			idleSet := cmd.Flags().Changed("idle")
			if boolCount(textSet, idleSet, waitExit, changed) != 1 {
				return usageError("exactly one of --text, --changed, --idle, --exit is required")
			}
			if textSet && text == "" {
				return usageError("--text needs a non-empty value")
			}
			if idleSet && idle <= 0 {
				return usageError("--idle needs a positive duration, for example 300ms")
			}
			if timeout < 0 {
				return usageError("--timeout must not be negative")
			}
			if interval <= 0 {
				interval = 50 * time.Millisecond
			}

			cond := waitCondition{kind: "exit", caseSensitive: caseSensitive}
			switch {
			case textSet:
				cond = waitCondition{kind: "text", text: text, caseSensitive: caseSensitive}
			case idleSet:
				cond = waitCondition{kind: "idle", idle: idle}
			case changed:
				cond = waitCondition{kind: "changed"}
			}

			sessionName, err := resolveSessionArg(args)
			if err != nil {
				return usageError("%v", err)
			}
			paths, err := session.ResolvePaths(sessionName)
			if err != nil {
				return err
			}

			result, err := waitForCondition(paths, sessionName, cond, timeout, interval)
			if err != nil {
				return err
			}

			if cond.kind == "exit" && result.ExitCode != nil {
				if err := writeWaitResult(cmd, result, asJSON, cond); err != nil {
					return err
				}
				if *result.ExitCode == 0 {
					return nil
				}
				// The child's status is the answer; no extra message.
				return &ExitError{Code: *result.ExitCode}
			}
			return writeWaitResult(cmd, result, asJSON, cond)
		},
	}

	cmd.Flags().StringVar(&text, "text", "", "wait until this text is on the rendered screen")
	cmd.Flags().DurationVar(&idle, "idle", 0, "wait until no output arrived for this duration")
	cmd.Flags().BoolVar(&waitExit, "exit", false, "wait until the child process exited")
	cmd.Flags().BoolVar(&changed, "changed", false, "wait until the screen text differs from the start of the wait")
	cmd.Flags().DurationVar(&timeout, "timeout", 0, "give up after this duration; 0 waits without limit")
	cmd.Flags().DurationVar(&interval, "interval", 50*time.Millisecond, "poll interval")
	cmd.Flags().BoolVar(&asJSON, "json", false, "print a JSON result")
	cmd.Flags().BoolVar(&caseSensitive, "case-sensitive", false, "match --text case exactly")
	return cmd
}

func writeWaitResult(cmd *cobra.Command, result waitResult, asJSON bool, cond waitCondition) error {
	out := cmd.OutOrStdout()
	if asJSON {
		data, err := json.MarshalIndent(result, "", "  ")
		if err != nil {
			return err
		}
		_, err = fmt.Fprintf(out, "%s\n", data)
		return err
	}
	switch cond.kind {
	case "text":
		_, err := fmt.Fprintf(out, "matched %q at line %d, column %d\n", cond.text, result.Line, result.Column)
		return err
	case "idle":
		_, err := fmt.Fprintf(out, "idle for %s\n", cond.idle)
		return err
	case "changed":
		if _, err := fmt.Fprintf(out, "screen changed on %d line(s): %s\n", len(result.Changes), lineNumbers(result.Changes)); err != nil {
			return err
		}
		return writeChanges(out, result.Changes)
	default:
		_, err := fmt.Fprintf(out, "child exited with %d\n", *result.ExitCode)
		return err
	}
}

// waitForCondition polls the session's sidecar state. It never holds the
// daemon busy: each probe is a short request/response over the control socket.
func waitForCondition(paths session.Paths, sessionName string, cond waitCondition, timeout, interval time.Duration) (waitResult, error) {
	start := time.Now()
	var deadline time.Time
	if timeout > 0 {
		deadline = start.Add(timeout)
	}

	var lastOutputAt time.Time
	lastChange := start

	var baseline string
	var haveBaseline bool
	if cond.kind == "changed" {
		snapshot, err := loadScreenSnapshot(paths, sessionName)
		if err != nil {
			return waitResult{}, err
		}
		baseline = snapshot.Text
		haveBaseline = true
	}

	for {
		state, err := probeStatus(paths, sessionName)
		if err != nil {
			return waitResult{}, err
		}

		switch cond.kind {
		case "exit":
			if !state.Running || (state.Held && state.ExitCode != nil) {
				if state.ExitCode == nil {
					return waitResult{}, fmt.Errorf("%w: session %q ended without a recorded exit code", session.ErrSessionNotRunning, sessionName)
				}
				code := *state.ExitCode
				return waitResult{Condition: "exit", ExitCode: &code, At: time.Now()}, nil
			}
		case "idle":
			// Output, not recorded bytes: after the recording cap the byte count
			// stops while the child keeps writing.
			if state.LastOutputAt.After(lastOutputAt) {
				lastOutputAt = state.LastOutputAt
				lastChange = time.Now()
			}
			if time.Since(lastChange) >= cond.idle {
				return waitResult{Condition: "idle", IdleMS: cond.idle.Milliseconds(), At: time.Now()}, nil
			}
			if !state.Running {
				return waitResult{}, fmt.Errorf("%w: session %q stopped before going idle", session.ErrSessionNotRunning, sessionName)
			}
		case "text":
			snapshot, err := session.QueryScreen(paths, sessionName)
			if err == nil {
				if match, ok := findScreenMatch(snapshot, cond.text, cond.caseSensitive); ok {
					return waitResult{
						Condition: "text",
						Matched:   match.Text,
						Line:      match.Line,
						Column:    match.Column,
						At:        time.Now(),
					}, nil
				}
			}
			if !state.Running {
				return waitResult{}, fmt.Errorf("%w: session %q stopped before the text appeared", session.ErrSessionNotRunning, sessionName)
			}
		case "changed":
			if !haveBaseline {
				break
			}
			snapshot, err := session.QueryScreen(paths, sessionName)
			if err == nil {
				if changes := diffLines(baseline, snapshot.Text); len(changes) > 0 {
					return waitResult{Condition: "changed", Changes: changes, At: time.Now()}, nil
				}
			}
			if !state.Running {
				return waitResult{}, fmt.Errorf("%w: session %q stopped before the screen changed", session.ErrSessionNotRunning, sessionName)
			}
		}

		if !deadline.IsZero() && !time.Now().Before(deadline) {
			return waitResult{}, fmt.Errorf("%w: %s", ErrWaitTimeout, describeWait(cond))
		}

		sleep := interval
		if !deadline.IsZero() {
			if remaining := time.Until(deadline); remaining < sleep {
				sleep = remaining
			}
		}
		if sleep > 0 {
			time.Sleep(sleep)
		}
	}
}

func describeWait(cond waitCondition) string {
	switch cond.kind {
	case "text":
		return fmt.Sprintf("text %q did not appear on the screen", cond.text)
	case "idle":
		return fmt.Sprintf("output did not go idle for %s", cond.idle)
	case "changed":
		return "the screen did not change"
	default:
		return "the child process did not exit"
	}
}

// probeStatus reads the live status, falling back to the metadata of a stopped
// session so wait can report the recorded exit code without a daemon.
func probeStatus(paths session.Paths, sessionName string) (protocol.Status, error) {
	state, err := session.QueryStatus(paths, sessionName)
	if err == nil {
		return state, nil
	}
	meta, metaErr := session.ReadMetadata(paths.MetaPath)
	if metaErr != nil {
		return protocol.Status{}, fmt.Errorf("%w: %s (no metadata at %s, socket %s)", session.ErrSessionNotRunning, sessionName, paths.MetaPath, paths.SocketPath)
	}
	if meta.DaemonGone() {
		// Waiting on a daemon that cannot answer would run into the timeout and
		// read like a slow program instead of a dead session.
		return protocol.Status{}, fmt.Errorf("%w: session %q: the daemon is gone (pid %d); remove the leftovers with remu rm %s", session.ErrSessionNotRunning, sessionName, meta.DaemonPID, sessionName)
	}
	return protocol.Status{
		Name:          meta.Name,
		Running:       meta.Running,
		Held:          meta.Held,
		BytesRecorded: meta.BytesRecorded,
		ExitCode:      meta.ExitCode,
	}, nil
}
