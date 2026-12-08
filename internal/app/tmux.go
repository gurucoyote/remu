package app

import (
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/gurucoyote/remu/internal/session"
	"github.com/gurucoyote/remu/internal/termstate"
)

// tmuxAnswers maps remu's exit codes onto the two a tmux user expects: 0 for
// success and 1 for any failure. The usage code stays 2, because a wrong call is
// a wrong call in both worlds. `wait-for --exit` is the one place that passes a
// child's own status through, and the README says so.
func tmuxExitCode(err error) error {
	if err == nil {
		return nil
	}
	var exitErr *ExitError
	if errors.As(err, &exitErr) && (exitErr.Code == ExitCodeUsage || exitErr.Err == nil) {
		return err
	}
	return &ExitError{Code: 1, Err: err}
}

// newTmuxCmd speaks the five tmux verbs agents actually use. It is a mapping,
// not a server: remu has one session with one child, no panes, no windows.
func newTmuxCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "tmux <verb>",
		Short: "Use the common tmux commands against a remu session",
		Long: "Maps tmux verbs onto remu: send-keys, capture-pane, has-session,\n" +
			"kill-session, new-session, list-sessions and wait-for. There are no panes,\n" +
			"windows, layouts or keybindings, and no tmux wire protocol: each verb calls\n" +
			"the remu command of the same meaning. A verb that needs a window or a pane\n" +
			"is refused with a reason instead of pretending.",
		Args: cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 {
				return usageError("a verb is required: send-keys, capture-pane, has-session, kill-session, new-session, list-sessions, wait-for")
			}
			return usageError("unknown tmux verb %q; known verbs: send-keys, capture-pane, has-session, kill-session, new-session, list-sessions, wait-for (windows and panes are refused on purpose)", args[0])
		},
	}
	cmd.AddCommand(
		newTmuxSendKeysCmd(),
		newTmuxCapturePaneCmd(),
		newTmuxHasSessionCmd(),
		newTmuxKillSessionCmd(),
		newTmuxNewSessionCmd(),
		newTmuxListSessionsCmd(),
		newTmuxWaitForCmd(),
		newTmuxRefusedCmd("new-window"),
		newTmuxRefusedCmd("split-window"),
		newTmuxRefusedCmd("select-pane"),
		newTmuxRefusedCmd("list-panes"),
	)
	return cmd
}

// tmuxTarget resolves -t, then a positional name, then REMU_SESSION.
func tmuxTarget(target string, args []string) (string, error) {
	if target != "" {
		return target, nil
	}
	if len(args) > 0 && args[0] != "" {
		return args[0], nil
	}
	return resolveSessionArg(nil)
}

func newTmuxSendKeysCmd() *cobra.Command {
	var target, origin string
	var literal bool

	cmd := &cobra.Command{
		Use:   "send-keys [-t session] [-l] key...",
		Short: "Type keys into the session",
		Long: "Like tmux send-keys: the arguments are sent as they are, with no Enter\n" +
			"appended. Enter, Tab, Space, Escape, Backspace and C-a..C-z are translated;\n" +
			"anything else is literal text. With -l every argument is literal, so a word\n" +
			"that looks like a key name reaches the child unchanged. Modifiers other\n" +
			"than Ctrl are not supported.",
		RunE: func(cmd *cobra.Command, args []string) error {
			name, err := tmuxTarget(target, nil)
			if err != nil {
				return usageError("%v", err)
			}
			if len(args) == 0 {
				return usageError("send-keys needs at least one key")
			}
			var payload []byte
			if literal {
				payload = []byte(strings.Join(args, ""))
			} else if payload, err = tmuxKeys(args); err != nil {
				return err
			}
			paths, err := session.ResolvePaths(name)
			if err != nil {
				return err
			}
			if _, err := session.SendInputFrom(paths, name, payload, false, origin); err != nil {
				return tmuxExitCode(err)
			}
			return nil
		},
	}
	cmd.Flags().StringVarP(&target, "target", "t", "", "session name")
	cmd.Flags().StringVar(&origin, "as", "tmux", "name recorded as who typed")
	cmd.Flags().BoolVarP(&literal, "literal", "l", false, "send the arguments literally instead of translating key names")
	return cmd
}

// tmuxKeys turns tmux key names into PTY bytes. Anything unknown is literal
// text, the way tmux treats a plain string argument.
func tmuxKeys(args []string) ([]byte, error) {
	var payload []byte
	for _, key := range args {
		switch key {
		case "Enter", "C-m":
			payload = append(payload, '\r')
		case "Tab", "C-i":
			payload = append(payload, '\t')
		case "Space":
			payload = append(payload, ' ')
		case "Escape", "Esc":
			payload = append(payload, 0x1b)
		case "BSpace", "Backspace":
			payload = append(payload, 0x7f)
		default:
			if seq, ok := ctrlLetter(key); ok {
				payload = append(payload, seq)
				continue
			}
			payload = append(payload, key...)
		}
	}
	return payload, nil
}

// ctrlLetter turns C-a..C-z into the control byte.
func ctrlLetter(key string) (byte, bool) {
	if len(key) != 3 || key[0] != 'C' || key[1] != '-' {
		return 0, false
	}
	c := key[2]
	if c >= 'a' && c <= 'z' {
		return c - 'a' + 1, true
	}
	if c >= 'A' && c <= 'Z' {
		return c - 'A' + 1, true
	}
	return 0, false
}

func newTmuxCapturePaneCmd() *cobra.Command {
	var target string
	var start string

	cmd := &cobra.Command{
		Use:   "capture-pane [-t session] [-S start]",
		Short: "Print the current screen",
		Long: "Prints the rendered screen as text, the same text `remu screen` prints.\n" +
			"The -p flag is accepted for familiarity and changes nothing.\n\n" +
			"-S takes tmux' spelling: a negative number includes that many lines\n" +
			"scrolled off above the screen (-S -100, or -S - for everything the\n" +
			"session kept), 0 is the screen alone, and a positive number starts at\n" +
			"that retained line. How much is kept comes from REMU_HISTORY.",
		RunE: func(cmd *cobra.Command, args []string) error {
			name, err := tmuxTarget(target, args)
			if err != nil {
				return usageError("%v", err)
			}
			paths, err := session.ResolvePaths(name)
			if err != nil {
				return err
			}
			history, fromLine, err := tmuxCaptureStart(start)
			if err != nil {
				return err
			}
			if history == 0 && fromLine == 0 {
				snapshot, err := loadScreenSnapshot(paths, name)
				if err != nil {
					return tmuxExitCode(err)
				}
				_, err = fmt.Fprint(cmd.OutOrStdout(), snapshot.Text)
				return err
			}
			snapshot, historyText, err := loadScreenWithHistory(paths, name, history)
			if err != nil {
				return tmuxExitCode(err)
			}
			_, err = fmt.Fprint(cmd.OutOrStdout(), renderScreenRange(snapshot, historyText, fromLine))
			return err
		},
	}
	cmd.Flags().StringVarP(&target, "target", "t", "", "session name")
	cmd.Flags().BoolP("print", "p", false, "print the screen (the default here)")
	cmd.Flags().StringVarP(&start, "start", "S", "", "first line to capture: -N lines back, - for all history, or a retained line")
	return cmd
}

// tmuxCaptureStart translates tmux' -S value into a history count and an
// optional absolute start line. tmux spells as many answers as its buffer has;
// remu only knows the ring size, so "-" asks for everything it kept.
func tmuxCaptureStart(value string) (history int, fromLine int, err error) {
	switch {
	case value == "":
		return 0, 0, nil
	case value == "-":
		ring, err := historyLines()
		if err != nil {
			return 0, 0, err
		}
		return ring, 0, nil
	}
	n, convErr := strconv.Atoi(value)
	if convErr != nil {
		return 0, 0, usageError("-S takes a line number or -, got %q", value)
	}
	switch {
	case n < 0:
		return -n, 0, nil
	case n == 0:
		return 0, 0, nil
	default:
		return historyLinesOrZero(), n, nil
	}
}

func historyLinesOrZero() int {
	ring, err := historyLines()
	if err != nil {
		return termstate.DefaultHistoryLines
	}
	return ring
}

func newTmuxHasSessionCmd() *cobra.Command {
	var target string

	cmd := &cobra.Command{
		Use:   "has-session [-t session]",
		Short: "Report whether the session is running",
		Long:  "Exit 0 when the session runs, 1 when it does not, like tmux has-session.",
		RunE: func(cmd *cobra.Command, args []string) error {
			name, err := tmuxTarget(target, args)
			if err != nil {
				return usageError("%v", err)
			}
			paths, err := session.ResolvePaths(name)
			if err != nil {
				return err
			}
			running, err := session.SessionRunning(paths, name)
			if err != nil || !running {
				return &ExitError{Code: 1}
			}
			return nil
		},
	}
	cmd.Flags().StringVarP(&target, "target", "t", "", "session name")
	return cmd
}

func newTmuxKillSessionCmd() *cobra.Command {
	var target string

	cmd := &cobra.Command{
		Use:   "kill-session [-t session]",
		Short: "Stop the session",
		Long:  "Same as `remu kill`, without printing the confirmation.",
		RunE: func(cmd *cobra.Command, args []string) error {
			name, err := tmuxTarget(target, args)
			if err != nil {
				return usageError("%v", err)
			}
			quiet := &cobra.Command{}
			quiet.SetOut(io.Discard)
			quiet.SetErr(io.Discard)
			return tmuxExitCode(killOneSession(quiet, name))
		},
	}
	cmd.Flags().StringVarP(&target, "target", "t", "", "session name")
	return cmd
}

func newTmuxWaitForCmd() *cobra.Command {
	var target, text string
	var idle time.Duration
	var wantExit bool
	var timeout time.Duration

	cmd := &cobra.Command{
		Use:   "wait-for [-t session] (--text X | --idle D | --exit)",
		Short: "Wait for the screen, idle output or the child",
		Long: "tmux waits for a named channel; remu has no channels, so the wait is on\n" +
			"the screen text (--text), quiet output (--idle) or the child's end (--exit).\n" +
			"With --exit the child's own status is the exit status, as in `remu wait --exit`.",
		RunE: func(cmd *cobra.Command, args []string) error {
			set := 0
			for _, v := range []bool{cmd.Flags().Changed("text"), cmd.Flags().Changed("idle"), wantExit} {
				if v {
					set++
				}
			}
			if set != 1 {
				return usageError("exactly one of --text, --idle, --exit is required")
			}
			name := target
			if name == "" && len(args) > 0 {
				name = args[0]
			}
			if name == "" {
				var err error
				name, err = resolveSessionArg(nil)
				if err != nil {
					return usageError("%v", err)
				}
			}
			paths, err := session.ResolvePaths(name)
			if err != nil {
				return err
			}

			cond := waitCondition{kind: "text", text: text}
			if cmd.Flags().Changed("idle") {
				cond = waitCondition{kind: "idle", idle: idle}
			}
			if wantExit {
				cond = waitCondition{kind: "exit"}
			}

			result, err := waitForCondition(paths, name, cond, timeout, 50*time.Millisecond)
			if err != nil {
				return tmuxExitCode(err)
			}
			if wantExit && result.ExitCode != nil && *result.ExitCode != 0 {
				return &ExitError{Code: *result.ExitCode}
			}
			return nil
		},
	}
	cmd.Flags().StringVarP(&target, "target", "t", "", "session name")
	cmd.Flags().StringVar(&text, "text", "", "wait until this text is on the screen")
	cmd.Flags().DurationVar(&idle, "idle", 500*time.Millisecond, "wait until the output is quiet for this long")
	cmd.Flags().BoolVar(&wantExit, "exit", false, "wait until the child exits")
	cmd.Flags().DurationVar(&timeout, "timeout", 0, "give up after this long (default: no limit)")
	return cmd
}
