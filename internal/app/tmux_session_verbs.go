package app

import (
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/gurucoyote/remu/internal/session"
)

// newTmuxNewSessionCmd maps `tmux new-session -d -s name cmd` onto remu start.
// tmux runs the words as a shell command, so remu does too; -d is accepted
// because remu starts nothing but detached sessions.
func newTmuxNewSessionCmd() *cobra.Command {
	var name string
	var detached bool
	var width, height int

	cmd := &cobra.Command{
		Use:   "new-session [-d] [-s name] [-x cols] [-y rows] [command...]",
		Short: "Start a detached session",
		Long: "Starts a session the way `remu start` does. There is no server and no\n" +
			"attached-by-default mode, so -d changes nothing; it is accepted so a\n" +
			"familiar call works. The remaining words are one shell command, run\n" +
			"through $SHELL -c exactly as tmux does. Without -s the call is a usage\n" +
			"error: every later command has to find the session by name.",
		Args: cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if name == "" {
				return usageError("new-session needs -s <name>: remu does not invent names, every later command looks the session up by name")
			}
			rows, cols := height, width
			if rows <= 0 || cols <= 0 {
				termRows, termCols := startupSize(0, 0)
				if rows <= 0 {
					rows = termRows
				}
				if cols <= 0 {
					cols = termCols
				}
			}
			err := startDetached(io.Discard, name, session.Config{
				Command: tmuxShellCommand(args),
				Rows:    rows,
				Cols:    cols,
			})
			return tmuxExitCode(err)
		},
	}
	cmd.Flags().BoolVarP(&detached, "detached", "d", false, "start detached (remu always does)")
	cmd.Flags().StringVarP(&name, "session-name", "s", "", "session name")
	cmd.Flags().IntVarP(&width, "width", "x", 0, "terminal columns for the child")
	cmd.Flags().IntVarP(&height, "height", "y", 0, "terminal rows for the child")
	return cmd
}

// tmuxShellCommand turns the words after new-session into what the child runs.
// tmux hands that line to the shell, so two words are one command, not argv;
// no words means the usual login shell from the daemon.
func tmuxShellCommand(args []string) []string {
	if len(args) == 0 {
		return nil
	}
	shell := os.Getenv("SHELL")
	if shell == "" {
		shell = "/bin/sh"
	}
	return []string{shell, "-c", strings.Join(args, " ")}
}

// newTmuxListSessionsCmd lists live sessions in tmux shape. Stopped openings are
// leftovers for `remu rm`, not sessions, so they are left out the way tmux
// leaves out a server that is not running.
func newTmuxListSessionsCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "list-sessions",
		Short: "List live sessions",
		Long: "Prints one line per running or held session, in the shape\n" +
			"\"<name>: running\". With nothing to show the exit code is 1 and the\n" +
			"message says no session is running, so a script can test it.",
		RunE: func(cmd *cobra.Command, args []string) error {
			infos, err := collectSessionInfos()
			if err != nil {
				return tmuxExitCode(err)
			}
			shown := 0
			for _, info := range infos {
				if !info.Running {
					continue
				}
				state := "running"
				if info.Held {
					state = "held"
				}
				if _, err := fmt.Fprintf(cmd.OutOrStdout(), "%s: %s\n", info.Session, state); err != nil {
					return tmuxExitCode(err)
				}
				shown++
			}
			if shown == 0 {
				return &ExitError{Code: 1, Err: fmt.Errorf("no session is running")}
			}
			return nil
		},
	}
}

// newTmuxRefusedCmd answers a window or pane verb honestly. Exit 2 marks a
// usage error, and the message points at the thing that does exist: one session
// per task.
func newTmuxRefusedCmd(verb string) *cobra.Command {
	return &cobra.Command{
		Use:                verb,
		Short:              "Refused: remu has one screen per session",
		DisableFlagParsing: true,
		Args:               cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return usageError("remu has one screen per session, so %s does not exist; run one task per session (remu start <name>, remu tmux new-session -d -s <name>) and list them with remu tmux list-sessions", verb)
		},
	}
}
